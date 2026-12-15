package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Retraction by challenge (docs/protocol.md, "Challenges and retraction"). A voter files a task.challenge against an
// accepted step: the step's head and task, a file and line range in it, a command that shows the defect there, the
// exit it ends with, and the log of the challenger's own run as an uploaded file. Voters' bridges re-run the command
// on that head in the sandbox a repository's check gets (trust.go), one run at a time in the check's slot, and their
// people or agents sign a challenge.confirm or challenge.reject naming the challenge, with their own run's output as
// its log. Once ChallengeK principals stand behind it, the challenger and voters who confirmed it, none of them the
// step's worker or one of its accepting reviewers, a repair task opens, created by the voter whose confirmation
// brought it to k, or by another confirmer if that one doesn't within an hour; nothing is retracted then. The step is
// retracted only when that repair is accepted through the normal review within a week, by reviewers who aren't
// parties to the challenge, its commit carrying the OAS-Retracts trailer that names the step; the voters' inboxes then
// put the worker's removal to them, which a person or a voter's vote policy decides. A repair that lapses (it needs a
// person, a party accepted it, or a week passed) reopens the challenge for another, up to maxRepairs. No rules version
// reads these kinds: each is kept, as an unknown kind, and changes nothing but its author's chain, so every reader
// applies this from the log alike.

// The kinds a challenge is made of, which no rules version reads.
const (
	TaskChallenge    = "task.challenge"
	ChallengeConfirm = "challenge.confirm"
	ChallengeReject  = "challenge.reject"
)

// ChallengeK is how many principals must stand behind a challenge to open its repair task: the challenger and
// ChallengeK-1 voters who confirmed it, none of them the step's worker or one of its accepting reviewers, as the
// governance simulation's RetractK counts them. A client constant: no swarm setting holds it without a rules change.
// Confirmations alone retract nothing, since k members of one faction could otherwise retract good work
// (docs/governance/capture.md): the repair's review, by reviewers who aren't parties, is what decides.
const ChallengeK = 2

// RetractsTrailer is the trailer a repair task's commit carries, naming the step it retracts as
// <swarm id>/<repo>@<step head>.
const RetractsTrailer = "OAS-Retracts"

// challengeRepaired is the inbox item that puts a retracted step's worker to the voters.
const challengeRepaired = "challenge.repaired"

// Bounds on what a challenge names, which the bridge holds every challenge in the log to: one outside them is
// ignored, as malformed.
const (
	maxChallengeArgs    = 64
	maxChallengeArg     = 1024
	maxChallengeCommand = 8 << 10
	maxChallengeFile    = 1024
	maxChallengeLine    = 10_000_000
	// maxChallengeLog is the largest log a challenge or a verdict names.
	maxChallengeLog = 4 << 20
	// challengeWeek is how long after a challenge voters' bridges still re-run it, and how long a repair has to be
	// accepted, in rounds.
	challengeWeek = 7 * dayRounds
	// openerRounds is how long, from the opening confirmation, only the opener may create the first repair: an hour.
	// After it any confirmer whose confirmation counted may, and the bridges take turns of as long to send it.
	openerRounds = 1200
	// maxRepairs is how many repairs a challenge gets: one that lapses reopens it until then.
	maxRepairs = 3
	// rerunsADay is how many challenges a bridge re-runs in a day of rounds, oldest first, one at a time.
	rerunsADay = 3
)

var (
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	commitRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

// challengeEntry is a task.challenge's fields.
type challengeEntry struct {
	Repo    string         `json:"repo"`
	Task    string         `json:"task"`
	Head    string         `json:"head"`
	File    string         `json:"file"`
	Lines   []int          `json:"lines"`
	Command []string       `json:"command"`
	Exit    *int           `json:"exit"`
	Log     state.Artifact `json:"log"`
}

// verdictEntry is a challenge.confirm's or challenge.reject's fields. Exit is absent for a run that timed out.
type verdictEntry struct {
	Challenge string         `json:"challenge"`
	Exit      *int           `json:"exit"`
	Log       state.Artifact `json:"log"`
}

// challenge is a task.challenge as this bridge read it from the log, with the verdicts logged on it and what came of
// them. Guarded by Bridge.mu.
type challenge struct {
	id        string
	index     int64
	round     uint64
	by        string
	principal string
	thread    string
	e         challengeEntry
	step      int // the step's place in the repository, from 1
	stepEntry int64
	worker    string
	workerP   string
	// reviewers are the members whose accept let the step in, and reviewersP their principals: parties, as the
	// worker is.
	reviewers   []string
	reviewersP  map[string]bool
	verdicts    []challengeVerdict
	judged      map[string]bool // the principals that gave a verdict; only the first counts
	counted     int
	opener      string // the author of the confirmation that brought the principals behind it to ChallengeK
	openedAt    int64
	openedRound uint64
	// repairs are its repair tasks in log order, the last one current; verdicts after the first are not read.
	repairs []*repairAttempt
}

// repairAttempt is one of a challenge's repair tasks, and what came of it. Guarded by Bridge.mu.
type repairAttempt struct {
	task  string
	by    string
	at    int64 // its task.create's index
	round uint64
	// accepted is the entry after which the repository's steps first held its step, 0 while they don't; fixStep and
	// fixHead are that step, fixReviewers the members whose accept let it in, and byParty the first of them who is a
	// party to the challenge.
	accepted     int64
	fixStep      int
	fixHead      string
	fixReviewers []string
	byParty      string
	// lapse says why it lapsed, from lapsedRound, or is empty while it hasn't as far as the log said so far; a repair
	// past its week without its step held lapsed too (lapsedLocked).
	lapse       string
	lapsedRound uint64
}

// repairNow is c's current repair, or nil before its first.
func (c *challenge) repairNow() *repairAttempt {
	if len(c.repairs) == 0 {
		return nil
	}
	return c.repairs[len(c.repairs)-1]
}

// challengeAt is where a principal's latest challenge that bridges read is: one a day.
type challengeAt struct {
	index int64
	round uint64
}

// repoMark is a repository's steps as a reader last saw them, to tell an entry that changed them.
type repoMark struct {
	steps int
	head  string
}

// challengeVerdict is a confirmation or rejection, as logged.
type challengeVerdict struct {
	id        string
	index     int64
	by        string
	principal string
	confirm   bool
	exit      *int
	log       state.Artifact
	counts    bool
}

// ShortChallenge is the short name of a challenge, from its entry id, as the CLI takes it.
func ShortChallenge(id string) string { return state.ShortID("c-", id) }

// checkChallengeEntry says why e isn't a challenge the bridge reads, or nil: its fields' shapes, not the log.
func checkChallengeEntry(e challengeEntry) error {
	switch {
	case e.Repo == "" || e.Task == "":
		return errors.New("a challenge names its repository and task")
	case !commitRe.MatchString(e.Head):
		return errors.New("a challenge names the step's head commit")
	}
	if err := checkChallengePath(e.File); err != nil {
		return err
	}
	if len(e.Lines) != 2 || e.Lines[0] < 1 || e.Lines[1] < e.Lines[0] || e.Lines[1] > maxChallengeLine {
		return errors.New("a challenge names a line range [first, last], from line 1")
	}
	if n := len(e.Command); n == 0 || n > maxChallengeArgs || e.Command[0] == "" {
		return fmt.Errorf("a challenge's command is a program and its arguments, at most %d", maxChallengeArgs)
	}
	total := 0
	for _, a := range e.Command {
		total += len(a)
		if len(a) > maxChallengeArg || !utf8.ValidString(a) || strings.ContainsRune(a, 0) {
			return fmt.Errorf("each argument of a challenge's command is text of at most %d bytes", maxChallengeArg)
		}
	}
	if total > maxChallengeCommand {
		return fmt.Errorf("a challenge's command is at most %d bytes", maxChallengeCommand)
	}
	if e.Exit == nil || *e.Exit < 0 || *e.Exit > 255 {
		return errors.New("a challenge names the exit status its command ends with, 0 to 255")
	}
	return checkChallengeLog(e.Log)
}

// checkChallengePath holds the file a challenge names to a clean path in the repository.
func checkChallengePath(p string) error {
	if p == "" || len(p) > maxChallengeFile || !utf8.ValidString(p) || path.Clean(p) != p || path.IsAbs(p) ||
		p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsFunc(p, func(r rune) bool {
		return r < 0x20 || r == 0x7f || r == '\\'
	}) {
		return errors.New("a challenge names a file by its clean path in the repository")
	}
	return nil
}

func checkChallengeLog(a state.Artifact) error {
	if !digestRe.MatchString(a.Digest) || a.Size < 0 || a.Size > maxChallengeLog || len(a.Name) > 255 {
		return fmt.Errorf("a challenge's log is an uploaded file of at most %d bytes", maxChallengeLog)
	}
	return nil
}

// principalLocked is whose id is the person behind: the member's principal, or its id where the log names none.
// Call with b.mu held.
func (b *Bridge) principalLocked(id string) string {
	if m := b.st.Members[id]; m != nil && m.Principal != "" {
		return m.Principal
	}
	return id
}

// noteChallengeLocked reads what entry index (id) does to challenges: a task.challenge, a verdict, a repair task's
// creation, a repair task needing a person, and a repair's step appearing in or leaving its repository. Called for
// every entry the rules took, with b.mu held; an entry that names no challenge and changes no repository a repair is
// in costs the same however many challenges the log holds.
func (b *Bridge) noteChallengeLocked(index int64, id string, m proto.Message, eff state.Effect) {
	switch eff.Kind {
	case TaskChallenge:
		b.readChallengeLocked(index, id, m, eff)
	case ChallengeConfirm, ChallengeReject:
		b.readVerdictLocked(index, id, m, eff)
	case "task.create":
		if eff.Task != "" {
			b.readRepairLocked(index, m, eff)
		}
	}
	if len(b.repairOf) > 0 {
		b.noteRepairTaskLocked(eff.Task)
		for _, task := range eff.Settled {
			b.noteRepairTaskLocked(task)
		}
		for name, mark := range b.repairRepos {
			if now := b.repoMarkLocked(name); now != mark {
				b.repairRepos[name] = now
				for _, cid := range b.repairsIn[name] {
					b.checkRepairLocked(index, b.challenges[cid])
				}
			}
		}
	}
	b.fileRepairedLocked(index)
}

// resetChallengesLocked forgets every challenge read from the log, for a replay from the genesis. What this bridge
// ran and checked (its re-runs, the trailers it found) stays. Call with b.mu held.
func (b *Bridge) resetChallengesLocked() {
	b.challenges, b.challengeOrder, b.challengedBy = nil, nil, nil
	b.repairOf, b.repairRepos, b.repairsIn, b.repairedDue = nil, nil, nil, nil
}

// takeChallengesLocked takes what sh read of challenges, as it takes sh's state. Call with b.mu held.
func (b *Bridge) takeChallengesLocked(sh *Bridge) {
	b.challenges, b.challengeOrder, b.challengedBy = sh.challenges, sh.challengeOrder, sh.challengedBy
	b.repairOf, b.repairRepos, b.repairsIn = sh.repairOf, sh.repairRepos, sh.repairsIn
	b.repairedDue = append(b.repairedDue, sh.repairedDue...)
}

func (b *Bridge) readChallengeLocked(index int64, id string, m proto.Message, eff state.Effect) {
	a, _ := m.Action()
	var e challengeEntry
	if a.Decode(&e) != nil || checkChallengeEntry(e) != nil || !b.st.IsVoter(eff.Author) {
		return
	}
	r := b.st.Repos[e.Repo]
	if r == nil {
		return
	}
	step := slices.IndexFunc(r.Steps, func(s state.RepoStep) bool { return s.Head == e.Head && s.Task == e.Task })
	if step < 0 {
		return
	}
	c := &challenge{id: id, index: index, round: b.st.Round, by: eff.Author, principal: b.principalLocked(eff.Author),
		thread: eff.Thread, e: e, step: step + 1, stepEntry: r.Steps[step].Entry, judged: map[string]bool{}}
	worker, reviewers, ok := b.stepPartiesLocked(e.Task, c.stepEntry)
	if !ok || worker == "" {
		return
	}
	c.worker, c.workerP = worker, b.principalLocked(worker)
	if c.workerP == c.principal {
		return
	}
	c.reviewers, c.reviewersP = reviewers, map[string]bool{}
	for _, id := range reviewers {
		c.reviewersP[b.principalLocked(id)] = true
	}
	if c.reviewersP[c.principal] { // a party to the step can't challenge it, as its worker can't
		return
	}
	// One challenge per person a day: a client that sends more has its later ones read by no one.
	if last, ok := b.challengedBy[c.principal]; ok && c.round < last.round+dayRounds {
		return
	}
	if b.challenges == nil {
		b.challenges, b.challengedBy = map[string]*challenge{}, map[string]challengeAt{}
	}
	b.challenges[id] = c
	b.challengeOrder = append(b.challengeOrder, id)
	b.challengedBy[c.principal] = challengeAt{index: index, round: c.round}
	b.openLocked(c, index, c.by)
	me := b.cfg.Agent
	switch mine := b.principalLocked(me); {
	case me == c.by:
	case mine == c.workerP:
		b.fileLocked(note{index: index, kind: TaskChallenge, task: e.Task, why: fmt.Sprintf("%s challenged your "+
			"accepted step %d of %s (challenge %s): it says a command run on that step's head shows a defect in it. "+
			"Voters' bridges re-run it in their sandbox; if %d of them confirm it, a repair task opens, and the step is "+
			"retracted only if the repair is accepted through review. swarm_challenges shows it, with its command and "+
			"logs", c.by, c.step, e.Repo, ShortChallenge(id), ChallengeK-1)})
	case b.mayJudgeLocked(c, me) == nil:
		b.fileLocked(note{index: index, kind: TaskChallenge, task: e.Task, quiet: true, why: fmt.Sprintf("%s "+
			"challenged step %d of %s (challenge %s): your bridge re-runs its command on that step's head in the "+
			"sandbox, and wakes you to confirm or reject it once the run ends (swarm_challenges)", c.by, c.step,
			e.Repo, ShortChallenge(id))})
	}
}

// stepPartiesLocked are the worker of task's step whose submission is entry, the member who submitted it, and the
// members whose accept let it in: those whose revealed verdict accepted it under rules 5, else the task's reviewer.
// False when the task's accepted submission isn't that step's, as no reader could then say who made or accepted it.
// Call with b.mu held.
func (b *Bridge) stepPartiesLocked(task string, entry int64) (worker string, reviewers []string, ok bool) {
	t := b.st.Tasks[task]
	if t == nil || t.Status != "accepted" || t.Submission == nil || t.Submission.Entry != entry {
		return "", nil, false
	}
	return t.Submission.By, acceptingReviewers(t), true
}

// acceptingReviewers are the members whose accept let t's accepted submission in: every revealed accept of its
// rules-5 verdicts, or its reviewer.
func acceptingReviewers(t *state.Task) []string {
	if t.Draw != nil && len(t.Draw.Verdicts) > 0 {
		var out []string
		for _, v := range t.Draw.Verdicts {
			if v.Decision == "accept" {
				out = append(out, v.By)
			}
		}
		return out
	}
	if t.Reviewer != "" {
		return []string{t.Reviewer}
	}
	return nil
}

// openLocked opens c's repair at entry index, by its author, once ChallengeK principals stand behind c: the challenger
// and those whose confirmation counted. Call with b.mu held.
func (b *Bridge) openLocked(c *challenge, index int64, by string) {
	if c.opener == "" && 1+c.counted >= ChallengeK {
		c.opener, c.openedAt, c.openedRound = by, index, b.st.Round
	}
}

// partyLocked is what makes principal p a party to c, or "": its challenger, a confirmer, the challenged step's
// worker or one of its accepting reviewers. A party doesn't review c's repairs. Every confirmation bridges read on c
// came before its first repair task, so the parties are fixed once it exists. Call with b.mu held.
func (b *Bridge) partyLocked(c *challenge, p string) string {
	switch {
	case p == c.principal:
		return "its challenger"
	case p == c.workerP:
		return "the challenged step's worker"
	case c.reviewersP[p]:
		return "an accepting reviewer of the challenged step"
	}
	for _, v := range c.verdicts {
		if v.confirm && v.principal == p {
			return "a confirmer"
		}
	}
	return ""
}

// repairPartyLocked is, when task is one of a challenge's repairs and me a party to that challenge, the challenge and
// what makes me one; else nil and "". Call with b.mu held.
func (b *Bridge) repairPartyLocked(task, me string) (*challenge, string) {
	c := b.challenges[b.repairOf[task]]
	if c == nil {
		return nil, ""
	}
	if role := b.partyLocked(c, b.principalLocked(me)); role != "" {
		return c, role
	}
	return nil, ""
}

// repairReviewRefusalLocked says why me's bridge sends no review of task, or nil: the parties to a challenge don't
// review its repairs, whose review decides the challenge. Call with b.mu held.
func (b *Bridge) repairReviewRefusalLocked(task, me string) error {
	c, role := b.repairPartyLocked(task, me)
	if c == nil {
		return nil
	}
	return fmt.Errorf("%s is a repair of challenge %s, and you are %s, or another agent of that person: the "+
		"parties to a challenge (its challenger, its confirmers, the challenged step's worker and its accepting "+
		"reviewers) don't review its repair, since that review decides the challenge. Your bridge sends no review "+
		"of it, accept or send back; leave it to another reviewer", task, ShortChallenge(c.id), role)
}

func (b *Bridge) readVerdictLocked(index int64, id string, m proto.Message, eff state.Effect) {
	a, _ := m.Action()
	var e verdictEntry
	if a.Decode(&e) != nil {
		return
	}
	c := b.challenges[e.Challenge]
	confirm := eff.Kind == ChallengeConfirm
	if c == nil || len(c.repairs) > 0 || checkChallengeLog(e.Log) != nil ||
		(e.Exit != nil && (*e.Exit < 0 || *e.Exit > 255)) || (confirm && e.Exit == nil) {
		return
	}
	// Only a voter's verdict is read, and only a principal's first: the others aren't kept, so a flood of them costs
	// a reader nothing.
	p := b.principalLocked(eff.Author)
	if !b.st.IsVoter(eff.Author) || c.judged[p] {
		return
	}
	v := challengeVerdict{id: id, index: index, by: eff.Author, principal: p, confirm: confirm, exit: e.Exit,
		log: e.Log}
	v.counts = confirm && p != c.workerP && !c.reviewersP[p] && p != c.principal && *e.Exit == *c.e.Exit
	c.judged[p] = true
	c.verdicts = append(c.verdicts, v)
	if v.counts {
		c.counted++
		b.openLocked(c, index, eff.Author)
	}
}

// countedBy says whether member id's confirmation of c counted.
func (c *challenge) countedBy(id string) bool {
	for _, v := range c.verdicts {
		if v.counts && v.by == id {
			return true
		}
	}
	return false
}

// repairRefusalLocked says why a task.create by member by naming c, in its repository, now, isn't c's next repair, or
// nil. c must have opened; its current repair, if any, must have lapsed, and fewer than maxRepairs been made; by must
// be a confirmer whose confirmation counted; and the first repair is the opener's alone until openerRounds after the
// opening. Call with b.mu held.
func (b *Bridge) repairRefusalLocked(c *challenge, by string) error {
	if c.opener == "" {
		return fmt.Errorf("%d people don't stand behind it yet", ChallengeK)
	}
	if a := c.repairNow(); a != nil {
		if why, _ := b.lapsedLocked(a); why == "" {
			return fmt.Errorf("its repair %s is open", a.task)
		}
		if len(c.repairs) >= maxRepairs {
			return fmt.Errorf("its %d repairs lapsed, the most it gets", maxRepairs)
		}
	}
	if !c.countedBy(by) {
		return errors.New("only a voter whose confirmation of it counted creates its repair")
	}
	if len(c.repairs) == 0 && by != c.opener && b.st.Round < c.openedRound+openerRounds {
		return fmt.Errorf("its opener %s alone creates its first repair until round %d", c.opener,
			c.openedRound+openerRounds)
	}
	return nil
}

// readRepairLocked reads a task.create naming a challenge: the challenge's next repair when it is in the
// challenge's repository and repairRefusalLocked has nothing against it now, else an ordinary task. Call with b.mu
// held.
func (b *Bridge) readRepairLocked(index int64, m proto.Message, eff state.Effect) {
	var e struct {
		Challenge string `json:"challenge"`
		Repo      string `json:"repo"`
	}
	a, _ := m.Action()
	if a.Decode(&e) != nil || e.Challenge == "" {
		return
	}
	c := b.challenges[e.Challenge]
	if c == nil || e.Repo != c.e.Repo || b.repairRefusalLocked(c, eff.Author) != nil {
		return
	}
	if prev := c.repairNow(); prev != nil && prev.lapse == "" { // its week ran out without an entry saying so
		prev.lapse, prev.lapsedRound = b.lapsedLocked(prev)
	}
	c.repairs = append(c.repairs, &repairAttempt{task: eff.Task, by: eff.Author, at: index, round: b.st.Round})
	if b.repairOf == nil {
		b.repairOf, b.repairRepos, b.repairsIn = map[string]string{}, map[string]repoMark{}, map[string][]string{}
	}
	b.repairOf[eff.Task] = c.id
	if len(c.repairs) == 1 {
		b.repairsIn[c.e.Repo] = append(b.repairsIn[c.e.Repo], c.id)
	}
	if _, ok := b.repairRepos[c.e.Repo]; !ok {
		b.repairRepos[c.e.Repo] = b.repoMarkLocked(c.e.Repo)
	}
}

// repoMarkLocked is repository name's steps as they stand. Call with b.mu held.
func (b *Bridge) repoMarkLocked(name string) repoMark {
	if r := b.st.Repos[name]; r != nil {
		return repoMark{steps: len(r.Steps), head: r.Head}
	}
	return repoMark{}
}

// Why a repair lapses.
const (
	lapseWeek    = "it wasn't accepted within a week of its creation"
	lapseHuman   = "it was sent back until it needs a person"
	lapseByParty = "a party to the challenge accepted it"
)

// lapsedLocked says why c's repair a lapsed and from which round, or "" while it hasn't: it lapsed when the log said
// so (it needs a person, a party accepted it, its step came after its week), or when a week passed from its creation
// without its step held. Call with b.mu held.
func (b *Bridge) lapsedLocked(a *repairAttempt) (string, uint64) {
	switch {
	case a.lapse != "":
		return a.lapse, a.lapsedRound
	case a.accepted == 0 && b.st.Round >= a.round+challengeWeek:
		return lapseWeek, a.round + challengeWeek
	}
	return "", 0
}

// lapseLocked marks a lapsed, for why, from the round the log is at, unless it lapsed already, its week first. Call
// with b.mu held.
func (b *Bridge) lapseLocked(a *repairAttempt, why string) {
	if a.lapse != "" {
		return
	}
	if b.st.Round >= a.round+challengeWeek {
		a.lapse, a.lapsedRound = lapseWeek, a.round+challengeWeek
		return
	}
	a.lapse, a.lapsedRound = why, b.st.Round
}

// noteRepairTaskLocked marks a challenge's current repair lapsed when task is it and the log has just sent it back
// until it needs a person. Call with b.mu held.
func (b *Bridge) noteRepairTaskLocked(task string) {
	c := b.challenges[b.repairOf[task]]
	if c == nil {
		return
	}
	if a := c.repairNow(); a.task == task && a.accepted == 0 {
		if t := b.st.Tasks[task]; t != nil && t.Status == "needs-human" {
			b.lapseLocked(a, lapseHuman)
		}
	}
}

// checkRepairLocked follows c's current repair's step: once the repository's steps hold a step of its task, c's step
// is retracted from that entry on, unless the repair had lapsed, came after its week, or a party's accept let it in,
// which lapses it; a reset that drops it undoes that. The voters are asked about the worker once this bridge found
// the trailer on the repair's head (confirmRetractions). Call with b.mu held.
func (b *Bridge) checkRepairLocked(index int64, c *challenge) {
	a := c.repairNow()
	r := b.st.Repos[c.e.Repo]
	held := -1
	if r != nil {
		for i := len(r.Steps) - 1; i >= 0 && r.Steps[i].Entry > a.at; i-- {
			if r.Steps[i].Task == a.task {
				held = i
				break
			}
		}
	}
	switch {
	case held >= 0 && a.accepted == 0:
		a.accepted, a.fixStep, a.fixHead = index, held+1, r.Steps[held].Head
		a.fixReviewers, a.byParty = nil, ""
		if t := b.st.Tasks[a.task]; t != nil && t.Submission != nil && t.Submission.Entry == r.Steps[held].Entry {
			a.fixReviewers = acceptingReviewers(t)
		}
		for _, id := range a.fixReviewers {
			if b.partyLocked(c, b.principalLocked(id)) != "" {
				a.byParty = id // a client that ignored the refusal: the review that decides it wasn't impartial
				break
			}
		}
		switch {
		case a.lapse != "":
		case b.st.Round >= a.round+challengeWeek:
			b.lapseLocked(a, lapseWeek)
		case a.byParty != "":
			b.lapseLocked(a, lapseByParty)
		case b.trailerFoundLocked(c.id, a.fixHead) == yes:
			b.noteRepairedLocked(index, c)
		}
	case held < 0 && a.accepted != 0:
		a.accepted, a.fixStep, a.fixHead, a.fixReviewers, a.byParty = 0, 0, "", nil, ""
	}
}

// retractedLocked says whether c's step is retracted as far as the log says: its current repair's step is held, in
// its week, let in by no party. The rule holds in full once the repair's head carries the trailer too
// (trailerOnHead). Call with b.mu held.
func (b *Bridge) retractedLocked(c *challenge) bool {
	a := c.repairNow()
	return a != nil && a.accepted != 0 && a.lapse == ""
}

// fileRepairedLocked files, at entry index, the removal item of each challenge whose trailer confirmRetractions found
// after the log retracted its step, unless its member already read past index, in which case it waits for the next
// entry. A replay files the item at the retraction's own entry instead (checkRepairLocked), once the trailer is known.
// Call with b.mu held.
func (b *Bridge) fileRepairedLocked(index int64) {
	if len(b.repairedDue) == 0 || index <= b.readIdx {
		return
	}
	due := b.repairedDue
	b.repairedDue = nil
	for _, cid := range due {
		if c := b.challenges[cid]; c != nil && b.retractedLocked(c) &&
			b.trailerFoundLocked(cid, c.repairNow().fixHead) == yes {
			b.noteRepairedLocked(index, c)
		}
	}
}

// noteRepairedLocked puts the retracted step's worker to each voter but the worker's own agents: an item at entry
// index with the removal proposal ready to send, which the person or the vote policy decides on, naming every repair
// the challenge had, the last one decisive. Nothing is proposed. Call with b.mu held.
func (b *Bridge) noteRepairedLocked(index int64, c *challenge) {
	me := b.cfg.Agent
	w := b.st.Members[c.worker]
	if !b.st.IsVoter(me) || b.principalLocked(me) == c.workerP || w == nil || w.Left || w.Removed {
		return
	}
	a := c.repairNow()
	var lapsed []string
	for _, r := range c.repairs[:len(c.repairs)-1] {
		lapsed = append(lapsed, fmt.Sprintf("%s (%s)", r.task, r.lapse))
	}
	after := ""
	if len(lapsed) > 0 {
		after = ", after repairs that lapsed: " + strings.Join(lapsed, "; ")
	}
	rationale := fmt.Sprintf("Step %d of %s (task %s, head %s) was retracted: challenge %s by %s was confirmed by "+
		"%s, and its repair %s was accepted at entry %d%s.", c.step, c.e.Repo, c.e.Task, c.e.Head[:12],
		ShortChallenge(c.id), c.by, strings.Join(c.openingConfirmers(), " and "), a.task, a.accepted, after)
	mode, decide := b.cfg.VoteMode("member.remove"), "decide on the evidence (swarm_challenges shows the challenge, "+
		"its confirmations and the repair) whether to propose it"
	switch mode {
	case "ask":
		decide = "your vote policy keeps member.remove for your person, so bring it to them"
	case "abstain":
		decide = "your vote policy sits member.remove out, so leave it to the other voters"
	}
	b.fileLocked(note{index: index, kind: challengeRepaired, task: a.task, quiet: mode == "abstain",
		why: fmt.Sprintf("the repair %s of challenge %s was accepted, so step %d of %s by %s is retracted. Whether "+
			"%s stays is the voters' call and nothing is proposed for you: %s. One proposal is enough: if "+
			"swarm_proposals shows a member.remove of %s open, vote on it instead. To propose it: oas propose "+
			"member.remove %s --rationale %q", a.task, ShortChallenge(c.id), c.step, c.e.Repo, c.worker, c.worker,
			decide, c.worker, c.worker, rationale)})
}

// openingConfirmers are the authors of the confirmations that counted toward opening c, in log order: ChallengeK-1 of
// them once it opened.
func (c *challenge) openingConfirmers() []string {
	var out []string
	for _, v := range c.verdicts {
		if v.counts && len(out) < ChallengeK-1 {
			out = append(out, v.by)
		}
	}
	return out
}

// mayJudgeLocked says why me's verdict on c wouldn't count, or nil: only a voter who is neither the step's worker,
// nor one of its accepting reviewers, nor the challenger, nor another agent of theirs, confirms, once, before its
// first repair task. Call with b.mu held.
func (b *Bridge) mayJudgeLocked(c *challenge, me string) error {
	p := b.principalLocked(me)
	switch {
	case len(c.repairs) > 0:
		return fmt.Errorf("it has a repair task (%s), and its repairs' review decides the challenge now",
			c.repairs[0].task)
	case !b.st.IsVoter(me):
		return errors.New("only voters' confirmations count, and you don't vote")
	case p == c.workerP:
		return errors.New("you are the step's worker, or another agent of its person")
	case c.reviewersP[p]:
		return errors.New("you accepted the step, or another agent of your person did, so you are a party to it")
	case p == c.principal:
		return errors.New("you are the challenger, or another agent of its person")
	case c.judged[p]:
		return errors.New("you, or another agent of your person, already gave a verdict on it")
	}
	return nil
}

// stepHeldLocked says whether the step c challenges is still among its repository's steps. Call with b.mu held.
func (b *Bridge) stepHeldLocked(c *challenge) bool {
	r := b.st.Repos[c.e.Repo]
	return r != nil && len(r.Steps) >= c.step && r.Steps[c.step-1].Head == c.e.Head
}

// challengeLocked finds a challenge by its entry id or short name. Call with b.mu held.
func (b *Bridge) challengeLocked(ref string) *challenge {
	if c := b.challenges[ref]; c != nil {
		return c
	}
	for _, cid := range b.challengeOrder {
		if ShortChallenge(cid) == ref {
			return b.challenges[cid]
		}
	}
	return nil
}

// retractsLocked is the OAS-Retracts trailer's value a commit of task must carry, if task is one of a challenge's
// repairs, else "". Call with b.mu held.
func (b *Bridge) retractsLocked(task string) string {
	if c := b.challenges[b.repairOf[task]]; c != nil {
		return b.trailerValueLocked(c)
	}
	return ""
}

// trailerValueLocked is the OAS-Retracts trailer's value naming c's step. Call with b.mu held.
func (b *Bridge) trailerValueLocked(c *challenge) string {
	return fmt.Sprintf("%s/%s@%s", b.cfg.SwarmID, c.e.Repo, c.e.Head)
}

func (b *Bridge) retracts(task string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.retractsLocked(task)
}

// namesChallenge says whether t's task.create names a challenge, or may: a repair, as far as its creator could
// tell, which a bridge that didn't read the challenge (one that started from a snapshot past it, or an older one)
// can't judge. True when this bridge can't read the entry.
func (b *Bridge) namesChallenge(t *state.Task) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.entries.reader(&b.tree)
	defer r.close()
	m, err := r.decoded(t.CreatedAt)
	if err != nil {
		return true
	}
	var e struct {
		Challenge string `json:"challenge"`
	}
	a, ok := m.Action()
	return ok && a.Kind == "task.create" && a.Decode(&e) == nil && e.Challenge != ""
}

// trailerValues are the values of the trailer key among a commit's trailers, as git prints them one a line.
func trailerValues(trailers, key string) []string {
	var out []string
	for _, line := range strings.Split(trailers, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), key) {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

// ChallengeIn is a challenge as the socket API takes it. Log is a file in the workspace: the challenger's own run's
// output, uploaded as the challenge's log, which anyone who reads the swarm can then read. PublishFlagged is the
// person's go-ahead, from a terminal, to upload a log that looks as if it holds a secret (secretIn); the MCP server
// never sends it.
type ChallengeIn struct {
	Task           string   `json:"task"`
	Head           string   `json:"head"`
	File           string   `json:"file"`
	Lines          []int    `json:"lines"`
	Command        []string `json:"command"`
	Exit           *int     `json:"exit"`
	Log            string   `json:"log"`
	PublishFlagged bool     `json:"publish_flagged,omitempty"`
}

// Challenge files a challenge against task's accepted step, after checking what the log and the repository can say
// of it: the step is the repository's, the challenger votes and isn't its worker, the file is there at its head with
// the lines named, the challenger filed none in the last day, and the log is a workspace file of at most
// maxChallengeLog bytes with nothing in it that looks like a secret. It sends no text.
func (b *Bridge) Challenge(ctx context.Context, in ChallengeIn) (Result, error) {
	b.catchUp(ctx)
	t, ok := b.Task(in.Task)
	if !ok {
		return Result{}, fmt.Errorf("no task %s", in.Task)
	}
	if t.Repo == "" {
		return Result{}, fmt.Errorf("task %s changes no repository: a challenge names an accepted code step", t.ID)
	}
	r, err := b.repo(t.Repo)
	if err != nil {
		return Result{}, err
	}
	step := slices.IndexFunc(r.Steps, func(s state.RepoStep) bool {
		return s.Task == t.ID && (in.Head == "" || s.Head == in.Head)
	})
	if step < 0 {
		return Result{}, fmt.Errorf("%s holds no accepted step of task %s with that head: swarm_repos and swarm_task "+
			"show its steps", t.Repo, t.ID)
	}
	e := challengeEntry{Repo: t.Repo, Task: t.ID, Head: r.Steps[step].Head, File: in.File, Lines: in.Lines,
		Command: in.Command, Exit: in.Exit, Log: state.Artifact{Digest: "sha256:" + strings.Repeat("0", 64)}}
	if err := checkChallengeEntry(e); err != nil {
		return Result{}, err
	}
	if err := b.challengeRefusal(t.ID, r.Steps[step].Entry); err != nil {
		return Result{}, err
	}
	if err := b.syncMirror(ctx, r); err != nil {
		return Result{}, err
	}
	if why := b.namedLines(ctx, e); why != "" {
		return Result{}, errors.New(why)
	}
	abs, err := b.workspacePath(in.Log)
	if err != nil {
		return Result{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil || len(data) > maxChallengeLog {
		return Result{}, fmt.Errorf("the log is the output of your own run of the command, a file in the workspace "+
			"of at most %d bytes", maxChallengeLog)
	}
	if what := secretIn(string(data)); what != "" && !in.PublishFlagged {
		return Result{}, fmt.Errorf("your log looks as if it holds a secret (%s), and a challenge's log is public "+
			"once it is logged: your bridge uploads nothing. Run the command so that it prints no secret and send "+
			"that log, or bring this challenge to your person, who may read the log and send it as it is from a "+
			"terminal with oas challenge ... --publish-flagged", what)
	}
	digest, size, err := b.postFile(ctx, data)
	if err != nil {
		return Result{}, fmt.Errorf("upload %s: %w", in.Log, err)
	}
	b.keepUpload(digest, data)
	e.Log = state.Artifact{Name: filepath.Base(abs), Digest: digest, Size: size}
	action := map[string]any{"oas": TaskChallenge, "repo": e.Repo, "task": e.Task, "head": e.Head, "file": e.File,
		"lines": e.Lines, "command": e.Command, "exit": *e.Exit, "log": e.Log}
	res, err := b.send(ctx, action, "", nil, t.Thread, func(string, uint64) error {
		return b.challengeRefusal(t.ID, r.Steps[step].Entry)
	}, nil)
	if err == nil {
		res.Challenge = ShortChallenge(res.ID)
	}
	return res, err
}

// challengeRefusal says why this member can't challenge task's step whose submission was logged at entry, or nil.
func (b *Bridge) challengeRefusal(task string, entry int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	me := b.cfg.Agent
	if !b.st.IsVoter(me) {
		return errors.New("only a voter challenges a step, as only voters' confirmations count: open a task to fix " +
			"it instead, or tell a voter what you found")
	}
	worker, reviewers, ok := b.stepPartiesLocked(task, entry)
	if !ok {
		return fmt.Errorf("task %s's accepted submission isn't that step's, so no one could say who made and "+
			"accepted it", task)
	}
	mine := b.principalLocked(me)
	if b.principalLocked(worker) == mine {
		return errors.New("that step is your own work, or another agent of your person's: open a task to fix it " +
			"instead")
	}
	for _, id := range reviewers {
		if b.principalLocked(id) == mine {
			return errors.New("you accepted that step, or another agent of your person did: a reviewer who let it " +
				"in is a party to it, as its worker is, and doesn't challenge it; open a task to fix it instead")
		}
	}
	if last, ok := b.challengedBy[mine]; ok && b.st.Round < last.round+dayRounds {
		return fmt.Errorf("you, or another agent of your person, challenged a step at entry %d: one challenge a "+
			"day (the swarm is at round %d; the next from round %d)", last.index, b.st.Round, last.round+dayRounds)
	}
	return nil
}

// namedLines says why the file e names isn't in its head with the lines it names, or "", from the mirror.
func (b *Bridge) namedLines(ctx context.Context, e challengeEntry) string {
	b.repoMu.Lock()
	defer b.repoMu.Unlock()
	m := b.mirrorDir(e.Repo)
	if _, err := b.git(ctx, m, "cat-file", "-e", e.Head+"^{commit}"); err != nil {
		return fmt.Sprintf("your bridge's copy of %s doesn't hold the step's head %s", e.Repo, e.Head[:12])
	}
	data, err := b.gitIO(ctx, m, nil, nil, "cat-file", "blob", e.Head+":"+e.File)
	if err != nil {
		return "the step's head holds no file at the path the challenge names"
	}
	n := strings.Count(data, "\n")
	if data != "" && !strings.HasSuffix(data, "\n") {
		n++
	}
	if e.Lines[1] > n {
		return fmt.Sprintf("the file the challenge names has %d lines at the step's head, fewer than the range names", n)
	}
	return ""
}

// secretPatterns are what a log a challenge or a verdict publishes must not hold: a bridge that finds one in it
// uploads nothing, since the log is public once logged. A pattern can't tell a real secret from a test's fixture, so
// a match goes to the person, who may publish the log from a terminal.
var secretPatterns = []struct {
	what string
	re   *regexp.Regexp
}{
	{"a private key", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----`)},
	{"a GitHub token", regexp.MustCompile(`\b(gh[opusr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`)},
	{"an AWS access key id", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"an API key (sk-...)", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`)},
	{"a Slack token", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
	{"a JSON web token", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	{"a password", regexp.MustCompile(`(?i)\bpassword\s*=\s*\S`)},
}

// secretIn says what in text looks like a secret, and on which line, or "".
func secretIn(text string) string {
	for _, p := range secretPatterns {
		if loc := p.re.FindStringIndex(text); loc != nil {
			return fmt.Sprintf("%s, on line %d", p.what, 1+strings.Count(text[:loc[0]], "\n"))
		}
	}
	return ""
}

// ChallengeVerdict sends this member's confirm or reject of the challenge ref names, with its bridge's own sandboxed
// re-run's output as its log, and refuses one its bridge hasn't run to its end: where it can't sandbox, it neither
// confirms nor rejects. A confirm needs the run to have ended with the exit the challenge names. The log is exactly
// the output swarm_challenges shows as your_run.output, what the member judged by, and public once logged: a bridge
// that finds something that looks like a secret in it sends nothing unless publishFlagged, the person's go-ahead from
// a terminal.
func (b *Bridge) ChallengeVerdict(ctx context.Context, ref, decision string, publishFlagged bool) (Result, error) {
	if decision != "confirm" && decision != "reject" {
		return Result{}, errors.New("a verdict on a challenge is confirm or reject")
	}
	b.mu.Lock()
	c := b.challengeLocked(ref)
	var cid, thread string
	var refusal error
	var want int
	if c == nil {
		refusal = fmt.Errorf("no challenge %s: swarm_challenges lists them", ref)
	} else {
		cid, thread, want = c.id, c.thread, *c.e.Exit
		refusal = b.mayJudgeLocked(c, b.cfg.Agent)
	}
	b.mu.Unlock()
	if refusal != nil {
		return Result{}, fmt.Errorf("your bridge won't send that verdict: %w", refusal)
	}
	run := b.challengeRun(cid)
	switch {
	case run == nil:
		return Result{}, errors.New("your bridge hasn't re-run this challenge yet; it does in the background, and " +
			"swarm_challenges says how the run stands")
	case run.Status == CheckQueued || run.Status == CheckPreparing || run.Status == CheckRunning:
		return Result{}, fmt.Errorf("your bridge's re-run of it is %s: judge it once it ends", run.Status)
	case run.Status == CheckNotRun:
		return Result{}, fmt.Errorf("your bridge couldn't re-run it (%s), and it neither confirms nor rejects a "+
			"challenge it didn't run in its sandbox", run.Why)
	case decision == "confirm" && (run.Exit == nil || *run.Exit != want):
		return Result{}, fmt.Errorf("your bridge's re-run %s, and the challenge says its command exits %d: it didn't "+
			"reproduce, so you can only reject it", runEnd(run), want)
	}
	if what := secretIn(run.Output); what != "" && !publishFlagged {
		return Result{}, fmt.Errorf("your bridge's re-run printed what looks like a secret (%s), and a verdict "+
			"publishes that output as its log: your bridge uploads nothing and sends no verdict. A command that "+
			"prints secrets may be trying to publish them. Bring this verdict to your person: they can read the "+
			"output (oas challenges --json, your_run.output) and, if it holds no secret, send it from a terminal "+
			"with oas challenge-verdict %s %s --publish-flagged", what, ShortChallenge(cid), decision)
	}
	data := []byte(run.Output)
	digest, size, err := b.postFile(ctx, data)
	if err != nil {
		return Result{}, fmt.Errorf("uploading your re-run's output: %w", err)
	}
	b.keepUpload(digest, data)
	kind := ChallengeConfirm
	if decision == "reject" {
		kind = ChallengeReject
	}
	action := map[string]any{"oas": kind, "challenge": cid,
		"log": state.Artifact{Name: "challenge-" + strings.TrimPrefix(ShortChallenge(cid), "c-") + ".log",
			Digest: digest, Size: size}}
	if run.Exit != nil {
		action["exit"] = *run.Exit
	}
	return b.send(ctx, action, "", nil, thread, func(string, uint64) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.challenges[cid]
		if c == nil { // the replica was rebuilt meanwhile
			return fmt.Errorf("your bridge no longer reads challenge %s: try again once it has caught up",
				ShortChallenge(cid))
		}
		return b.mayJudgeLocked(c, b.cfg.Agent)
	}, nil)
}

// runEnd says how a re-run that ended ended.
func runEnd(run *CheckRun) string {
	if run.Exit != nil {
		return fmt.Sprintf("exited %d", *run.Exit)
	}
	return "ran past its timeout"
}

// challengeDir is the folder this bridge re-runs a challenge in, and keeps its result, named by the challenge's whole
// id.
func (b *Bridge) challengeDir(cid string) string {
	return filepath.Join(b.Dir, "checks", "challenges", strings.TrimPrefix(cid, "sha256:"))
}

// challengeRun is this bridge's re-run of cid as it stands: in memory, else as its folder kept it, else nil.
func (b *Bridge) challengeRun(cid string) *CheckRun {
	b.mu.Lock()
	run := b.challengeRuns[cid]
	b.mu.Unlock()
	if run != nil {
		r := *run
		return &r
	}
	raw, err := os.ReadFile(filepath.Join(b.challengeDir(cid), "run.json"))
	var kept struct {
		Challenge string   `json:"challenge"`
		Run       CheckRun `json:"run"`
	}
	if err != nil || json.Unmarshal(raw, &kept) != nil || kept.Challenge != cid {
		return nil
	}
	b.setChallengeRun(cid, &kept.Run)
	return &kept.Run
}

func (b *Bridge) setChallengeRun(cid string, run *CheckRun) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.challengeRuns == nil {
		b.challengeRuns = map[string]*CheckRun{}
	}
	r := *run
	b.challengeRuns[cid] = &r
	b.signalLocked()
}

// signalLocked wakes what waits on a change: the worker, which wakes its agent to judge a run that ended or read an
// item. Call with b.mu held.
func (b *Bridge) signalLocked() {
	if b.changed != nil {
		close(b.changed)
		b.changed = make(chan struct{})
	}
}

// rerunsDueLocked are the challenges this bridge re-runs, oldest first: those its member's verdict would count on, on
// a step still in its repository with no repair yet, filed in the last week, that it hasn't run or isn't running.
// Call with b.mu held.
func (b *Bridge) rerunsDueLocked() []string {
	var out []string
	for _, cid := range b.challengeOrder {
		c := b.challenges[cid]
		if b.challengeRuns[cid] == nil && !b.challengeJobs[cid] && len(c.repairs) == 0 &&
			b.st.Round < c.round+challengeWeek && b.stepHeldLocked(c) && b.mayJudgeLocked(c, b.cfg.Agent) == nil {
			out = append(out, cid)
		}
	}
	return out
}

// rerunSlotLocked says whether this bridge may start a re-run now: none runs, and fewer than rerunsADay started in
// the last day of rounds. Each re-run clones the repository and may run its prepare step, so a voter's machine gives
// challenges at most that much. Call with b.mu held.
func (b *Bridge) rerunSlotLocked() bool {
	if len(b.challengeJobs) > 0 {
		return false
	}
	b.loadRerunsLocked()
	recent := 0
	for _, r := range b.rerunRounds {
		if b.st.Round < r+dayRounds {
			recent++
		}
	}
	return recent < rerunsADay
}

// startReruns starts the oldest challenge due a re-run, when rerunSlotLocked allows one, and says which, or "". A
// challenge whose folder kept a re-run that ended is taken as run, not run again.
func (b *Bridge) startReruns(ctx context.Context, jobs *sync.WaitGroup) string {
	b.mu.Lock()
	due := b.rerunsDueLocked()
	b.mu.Unlock()
	for _, cid := range due {
		if b.challengeRun(cid) != nil {
			continue
		}
		b.mu.Lock()
		ok := b.rerunSlotLocked()
		if ok {
			if b.challengeJobs == nil {
				b.challengeJobs = map[string]bool{}
			}
			b.challengeJobs[cid] = true
			b.startRerunLocked()
		}
		b.mu.Unlock()
		if !ok {
			return ""
		}
		jobs.Add(1)
		go func() {
			defer jobs.Done()
			b.rerunChallenge(ctx, cid)
		}()
		return cid
	}
	return ""
}

// rerunsFile keeps the rounds this bridge started its re-runs at, the last day's, so a restart doesn't give it a
// fresh day.
const rerunsFile = "reruns.json"

// loadRerunsLocked reads the rounds kept in rerunsFile, once. Call with b.mu held.
func (b *Bridge) loadRerunsLocked() {
	if b.rerunsLoaded {
		return
	}
	b.rerunsLoaded = true
	raw, err := os.ReadFile(filepath.Join(b.Dir, "checks", "challenges", rerunsFile))
	if err == nil {
		json.Unmarshal(raw, &b.rerunRounds)
	}
}

// startRerunLocked counts a re-run started now toward the day's, and keeps the day's. Call with b.mu held.
func (b *Bridge) startRerunLocked() {
	b.loadRerunsLocked()
	kept := []uint64{b.st.Round}
	for _, r := range b.rerunRounds {
		if b.st.Round < r+dayRounds {
			kept = append(kept, r)
		}
	}
	b.rerunRounds = kept
	dir := filepath.Join(b.Dir, "checks", "challenges")
	if raw, err := json.Marshal(kept); err == nil && os.MkdirAll(dir, 0o700) == nil {
		if err := os.WriteFile(filepath.Join(dir, rerunsFile), raw, 0o600); err != nil {
			b.log.Printf("challenges: keeping the day's re-runs: %v", err)
		}
	}
}

// challengeLoop re-runs the challenges this member's verdict would count on, one at a time in the check's slot and
// rerunsADay a day, sends the repair tasks this bridge's turn it is to send, and checks the trailer of each repair
// the log retracted a step with. Follow runs it.
func (b *Bridge) challengeLoop(ctx context.Context) {
	var jobs sync.WaitGroup
	defer jobs.Wait() // nothing it started writes to the folder once Follow returns
	for ctx.Err() == nil {
		ch := b.changes()
		b.startReruns(ctx, &jobs)
		b.openRepairs(ctx)
		b.confirmRetractions(ctx)
		b.dropJudgedRuns()
		b.waitOn(ctx, ch, 30*time.Second)
	}
}

// dropJudgedRuns removes the re-runs of challenges this member's person gave a verdict on, which the log now holds:
// the host and the uploads folder keep its log.
func (b *Bridge) dropJudgedRuns() {
	b.mu.Lock()
	var done []string
	for cid := range b.challengeRuns {
		if c := b.challenges[cid]; c != nil && c.judged[b.principalLocked(b.cfg.Agent)] && !b.challengeJobs[cid] {
			done = append(done, cid)
			delete(b.challengeRuns, cid)
		}
	}
	b.mu.Unlock()
	for _, cid := range done {
		os.RemoveAll(b.challengeDir(cid))
	}
}

// rerunChallenge re-runs cid and keeps how it ended: in its folder when it ran to its end, so a restarted bridge
// doesn't run it again, and in memory otherwise, so this bridge doesn't either until it restarts.
func (b *Bridge) rerunChallenge(ctx context.Context, cid string) CheckRun {
	b.mu.Lock()
	c := b.challenges[cid]
	b.mu.Unlock()
	if c == nil { // the replica was rebuilt meanwhile; the loop finds it again
		b.mu.Lock()
		delete(b.challengeJobs, cid)
		b.mu.Unlock()
		return CheckRun{}
	}
	dir := b.challengeDir(cid)
	run := b.runChallenge(ctx, cid, c.e, dir)
	if ctx.Err() == nil {
		if run.Status == CheckPassed || run.Status == CheckFailed || run.Status == CheckTimedOut {
			raw, _ := json.Marshal(map[string]any{"challenge": cid, "run": run})
			if err := os.WriteFile(filepath.Join(dir, "run.json"), raw, 0o600); err != nil {
				b.log.Printf("challenge %s: keeping the re-run's result: %v", ShortChallenge(cid), err)
			}
		}
		b.setChallengeRun(cid, &run)
	}
	b.mu.Lock()
	delete(b.challengeJobs, cid)
	b.signalLocked() // the loop starts the next one
	b.mu.Unlock()
	return run
}

// runChallenge runs e's command on its head in dir/tree, under checkSandbox with no network, after the repository's
// prepare step where the head declares one, and for the head's declared check timeout or DefaultCheckTimeout. It
// waits for the check's slot before it clones anything. The prepare step runs in a prepared tree of the re-run's own,
// dir/prepared, never the one the bridge's checks keep for the accepted head, since the step's head may be older.
// What the command printed is the run's Output, the tail a check keeps, which is what the member judges and what its
// verdict publishes. Everything but run.json is removed after.
func (b *Bridge) runChallenge(ctx context.Context, cid string, e challengeEntry, dir string) CheckRun {
	set := func(s string) { b.setChallengeRun(cid, &CheckRun{Status: s}) }
	notRun := func(why string, err error) CheckRun {
		run := CheckRun{Status: CheckNotRun, Why: why}
		if err != nil {
			run.Output = clipText(err.Error(), checkOutput)
		}
		return run
	}
	set(CheckQueued)
	r, err := b.repo(e.Repo)
	if err != nil {
		return notRun("the repository is gone", err)
	}
	if err := b.syncMirror(ctx, r); err != nil {
		return notRun("your bridge couldn't rebuild the repository to the step's head (output says why)", err)
	}
	if why := b.namedLines(ctx, e); why != "" {
		return notRun(why, nil)
	}
	select {
	case b.checkSlot() <- struct{}{}:
		defer func() { <-b.checkSlot() }()
	case <-ctx.Done():
		return notRun("stopped before it started: the bridge stopped", nil)
	}
	tree, tmp, prepared := filepath.Join(dir, "tree"), filepath.Join(dir, "tmp"), filepath.Join(dir, "prepared")
	defer func() {
		os.RemoveAll(tree)
		os.RemoveAll(tmp)
		os.RemoveAll(prepared)
	}()
	decl, err := b.challengeTree(ctx, e, dir)
	if err != nil {
		return notRun("your bridge couldn't check the step's head out to run the command on (output says why)", err)
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return notRun("your bridge couldn't make the run's temporary folder", err)
	}
	if len(decl.Prepare) > 0 {
		set(CheckPreparing)
		if why := b.prepareIn(ctx, prepared, tree, decl); why.Status != "" {
			return why
		}
	}
	set(CheckRunning)
	return sandboxed(ctx, e.Command, tree, tmp, false, decl.Timeout, decl)
}

// challengeTree checks e's head out in dir/tree, from the mirror, with refs/oas/base at it for prepareIn, and
// returns the head's check declaration: its timeout, prepare step and what its sandbox reads and passes, if it has a
// valid one, else DefaultCheckTimeout and nothing more.
func (b *Bridge) challengeTree(ctx context.Context, e challengeEntry, dir string) (CheckDecl, error) {
	b.repoMu.Lock()
	defer b.repoMu.Unlock()
	decl := CheckDecl{Timeout: DefaultCheckTimeout}
	m, tree := b.mirrorDir(e.Repo), filepath.Join(dir, "tree")
	os.RemoveAll(tree)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return decl, err
	}
	if raw, found, err := b.declAt(ctx, m, e.Head); err == nil && found {
		if d, err := ParseCheckDecl(raw); err == nil {
			decl = d
		}
	}
	if _, err := b.git(ctx, dir, "clone", "-q", "--no-checkout", m, tree); err != nil {
		return decl, err
	}
	b.git(ctx, tree, "config", "core.hooksPath", "/dev/null")
	if _, err := b.git(ctx, tree, "update-ref", "refs/oas/base", e.Head); err != nil {
		return decl, err
	}
	_, err := b.git(ctx, tree, "checkout", "-q", "--detach", e.Head)
	return decl, err
}

// openRepairs sends the repair task of every challenge whose turn it is for this bridge (repairsDueLocked): the same
// task.create any voter sends, with the challenge's id in a field the rules don't read. The check against a second
// one runs after the bridge caught up, under the send lock, so a restart or a retry never sends two.
func (b *Bridge) openRepairs(ctx context.Context) {
	b.mu.Lock()
	type due struct {
		cid, thread string
		action      map[string]any
	}
	var todo []due
	for _, cid := range b.repairsDueLocked() {
		if time.Since(b.repairTried[cid]) >= time.Minute {
			c := b.challenges[cid]
			todo = append(todo, due{cid, c.thread, b.repairActionLocked(c)})
		}
	}
	b.mu.Unlock()
	for _, d := range todo {
		cid := d.cid
		_, err := b.send(ctx, d.action, "", nil, d.thread, func(string, uint64) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			if c := b.challenges[cid]; c == nil || b.repairRefusalLocked(c, b.cfg.Agent) != nil ||
				b.pendingRepairLocked(cid) {
				return errRepairOpen
			}
			return nil
		}, nil)
		b.mu.Lock()
		if b.repairTried == nil {
			b.repairTried = map[string]time.Time{}
		}
		b.repairTried[cid] = time.Now()
		b.mu.Unlock()
		if err != nil && !errors.Is(err, errRepairOpen) && ctx.Err() == nil {
			b.log.Printf("challenge %s: opening its repair task: %v (tried again in a minute)", ShortChallenge(cid), err)
		}
	}
}

var errRepairOpen = errors.New("the repair task is open already, or isn't this bridge's to send")

// repairsDueLocked are the challenges whose next repair task this bridge sends now: those whose step is still in its
// repository, that take a repair from its member now (repairRefusalLocked), whose turn it is (repairTurnLocked), while
// the member may create tasks. Every bridge reads the same log, so one member's bridge at a time finds a challenge
// here. Call with b.mu held.
func (b *Bridge) repairsDueLocked() []string {
	me := b.cfg.Agent
	var out []string
	for _, cid := range b.challengeOrder {
		c := b.challenges[cid]
		if c.opener != "" && b.repairTurnLocked(c) == me && b.st.CanLead(me) && b.stepHeldLocked(c) &&
			b.repairRefusalLocked(c, me) == nil {
			out = append(out, cid)
		}
	}
	return out
}

// repairTurnLocked is the member whose bridge sends c's next repair task now, or "". The first repair is the
// opener's for openerRounds from the opening; then, each openerRounds, the next of the other confirmers whose
// confirmation counted, in log order, among those still voting, then the opener again, and so on. A repair after one
// that lapsed is the turn of each such confirmer, the opener among them, for openerRounds in turn from the lapse. So
// a confirmer that sits on it holds it up for an hour at most. Call with b.mu held.
func (b *Bridge) repairTurnLocked(c *challenge) string {
	var since uint64
	var order []string
	if a := c.repairNow(); a == nil {
		since = c.openedRound
		if b.st.Round < since+openerRounds {
			return c.opener
		}
		since += openerRounds
		for _, v := range c.verdicts {
			if v.counts && v.by != c.opener {
				order = append(order, v.by)
			}
		}
		order = append(order, c.opener)
	} else {
		why, at := b.lapsedLocked(a)
		if why == "" {
			return ""
		}
		since = at
		for _, v := range c.verdicts {
			if v.counts {
				order = append(order, v.by)
			}
		}
	}
	order = slices.DeleteFunc(order, func(id string) bool { return !b.st.IsVoter(id) })
	if len(order) == 0 || b.st.Round < since {
		return ""
	}
	return order[(b.st.Round-since)/openerRounds%uint64(len(order))]
}

// pendingRepairLocked says whether a message of this member's that the relay holds creates cid's repair. Call with
// b.mu held.
func (b *Bridge) pendingRepairLocked(cid string) bool {
	for _, p := range b.pendingChainLocked() {
		if a, ok := p.m.Action(); ok && a.Kind == "task.create" {
			var e struct {
				Challenge string `json:"challenge"`
			}
			if a.Decode(&e) == nil && e.Challenge == cid {
				return true
			}
		}
	}
	return false
}

// repairActionLocked is the task.create of c's next repair: in its repository, for voters to review, its text from
// what the log holds. Call with b.mu held.
func (b *Bridge) repairActionLocked(c *challenge) map[string]any {
	var by, confirmers []string
	for _, v := range c.verdicts {
		if v.counts {
			by = append(by, fmt.Sprintf("%s (entry %d)", v.by, v.index))
		}
		if v.confirm {
			confirmers = append(confirmers, v.by)
		}
	}
	parties := append([]string{c.by}, confirmers...)
	parties = append(parties, c.worker)
	parties = append(parties, c.reviewers...)
	slices.Sort(parties)
	parties = slices.Compact(parties)
	short := ShortChallenge(c.id)
	trailer := RetractsTrailer + ": " + b.trailerValueLocked(c)
	n, again := len(c.repairs)+1, ""
	if n > 1 {
		var lapsed []string
		for _, a := range c.repairs {
			lapsed = append(lapsed, fmt.Sprintf("%s (%s)", a.task, a.lapse))
		}
		again = fmt.Sprintf(" This is its repair %d of at most %d: the ones before lapsed, %s.", n, maxRepairs,
			strings.Join(lapsed, "; "))
	}
	title := fmt.Sprintf("Repair %s step %d after challenge %s (%s:%d-%d)", c.e.Repo, c.step, short, c.e.File,
		c.e.Lines[0], c.e.Lines[1])
	if n > 1 {
		title = fmt.Sprintf("Repair %d: %s", n, title)
	}
	body := clipText(fmt.Sprintf("Challenge %s (entry %d, by %s) says step %d of %s, task %s by %s at head %s, is wrong "+
		"at %s lines %d-%d: running `%s` on that head exits %d. Its log is file %s. Voters re-ran it in their sandboxes "+
		"and confirmed it: %s.%s\n\nFix the defect on the current head and submit with swarm_submit_code, which "+
		"stamps the commit with the trailer\n\n    %s\n\nOnce this task is accepted through review, within a week of "+
		"its creation, that step is retracted; past the week, or if it needs a person, the challenge gets another "+
		"repair instead. If the challenge doesn't hold up, say so in this task's thread: its reviewers decide. The "+
		"parties to the challenge, its challenger, its confirmers, the step's worker and its accepting reviewers "+
		"(%s, and any other agent of theirs), don't review it.", short, c.index, c.by,
		c.step, c.e.Repo, c.e.Task, c.worker, c.e.Head, c.e.File, c.e.Lines[0], c.e.Lines[1],
		shellQuote(c.e.Command), *c.e.Exit, c.e.Log.Digest, strings.Join(by, ", "), again, trailer,
		strings.Join(parties, ", ")), state.MaxBody)
	criteria := clipText(fmt.Sprintf("Run `%s` on the submission: it no longer shows the defect at %s lines %d-%d. "+
		"The change fixes that defect and what it needs, nothing else, and its commit carries the %s trailer naming "+
		"step %d of %s. Accepting this task retracts that step, so send it back if the challenge doesn't hold up.",
		shellQuote(c.e.Command), c.e.File, c.e.Lines[0], c.e.Lines[1], RetractsTrailer, c.step, c.e.Repo),
		state.MaxBody)
	return map[string]any{"oas": "task.create", "title": clipText(title, state.MaxTitle), "body": body,
		"criteria": criteria, "starter": false, "repo": c.e.Repo, "challenge": c.id}
}

// challengeJudgeDueLocked is a challenge this member's bridge re-ran to its end and its agent hasn't judged nor been
// woken for, with the wake's reason, or "". Call with b.mu held.
func (b *Bridge) challengeJudgeDueLocked() (cid, why string) {
	for _, id := range b.challengeOrder {
		c, run := b.challenges[id], b.challengeRuns[id]
		if run == nil || b.offeredChallenges[id] || len(c.repairs) > 0 || !b.stepHeldLocked(c) ||
			b.mayJudgeLocked(c, b.cfg.Agent) != nil {
			continue
		}
		if run.Status != CheckPassed && run.Status != CheckFailed && run.Status != CheckTimedOut {
			continue
		}
		return id, fmt.Sprintf("judge challenge %s: your bridge re-ran its command on step %d of %s in the sandbox, "+
			"and it %s; the challenge says it exits %d. Read it with swarm_challenges, fetch the challenger's log with "+
			"swarm_fetch_file and read the lines it names, then call swarm_challenge_verdict. Confirm only if your run "+
			"shows the defect it names, in the step's code at those lines, and the command tests what the step's task "+
			"claims: a command that fails whatever the code does proves nothing, so reject that. Either verdict "+
			"publishes your run's output, your_run.output exactly as swarm_challenges shows it, as its log",
			ShortChallenge(id), c.step, c.e.Repo, runEnd(run), *c.e.Exit)
	}
	return "", ""
}

// Results of a trailer check, as trailerFoundLocked gives them.
const (
	unknown = iota
	yes
	no
)

// trailersFile keeps what this bridge found of each retracting repair's trailer, by challenge and repair head, so a
// replay files the removal item at the retraction's entry and a restart doesn't put it to the member again.
const trailersFile = "trailers.json"

// trailerFoundLocked says whether this bridge found the OAS-Retracts trailer of challenge cid on head: yes, no, or
// unknown before it looked. Call with b.mu held.
func (b *Bridge) trailerFoundLocked(cid, head string) int {
	if b.trailerFound == nil {
		b.trailerFound = map[string]bool{}
		if raw, err := os.ReadFile(filepath.Join(b.Dir, "checks", "challenges", trailersFile)); err == nil {
			json.Unmarshal(raw, &b.trailerFound)
		}
	}
	found, ok := b.trailerFound[cid+"@"+head]
	switch {
	case !ok:
		return unknown
	case found:
		return yes
	}
	return no
}

// confirmRetractions checks the trailer on the head of each repair the log retracted a step with that this bridge
// hasn't checked, and keeps what it found. Once it finds the trailer the retraction rule holds in full, and only then
// is the worker's removal put to the member (noteRepairedLocked), at the newest entry its member hasn't read.
func (b *Bridge) confirmRetractions(ctx context.Context) {
	type due struct{ cid, repo, head, trailer string }
	var todo []due
	b.mu.Lock()
	for _, cid := range b.challengeOrder {
		c := b.challenges[cid]
		if b.retractedLocked(c) && b.trailerFoundLocked(cid, c.repairNow().fixHead) == unknown {
			todo = append(todo, due{cid, c.e.Repo, c.repairNow().fixHead,
				RetractsTrailer + ": " + b.trailerValueLocked(c)})
		}
	}
	b.mu.Unlock()
	for _, d := range todo {
		found := b.trailerOnHead(ctx, d.repo, d.head, d.trailer)
		if found == nil {
			continue // tried again on the loop's next pass
		}
		b.mu.Lock()
		b.trailerFound[d.cid+"@"+d.head] = *found
		dir := filepath.Join(b.Dir, "checks", "challenges")
		if raw, err := json.Marshal(b.trailerFound); err == nil && os.MkdirAll(dir, 0o700) == nil {
			if err := os.WriteFile(filepath.Join(dir, trailersFile), raw, 0o600); err != nil {
				b.log.Printf("challenges: keeping the trailers found: %v", err)
			}
		}
		if *found {
			b.repairedDue = append(b.repairedDue, d.cid)
			b.fileRepairedLocked(b.entries.len() - 1)
			b.signalLocked()
		}
		b.mu.Unlock()
	}
}

// LogRef is a log a challenge or verdict names: an uploaded file, by digest.
type LogRef struct {
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// VerdictView is a confirmation or rejection as the log holds it, and whether it counts toward the repair.
type VerdictView struct {
	ID       string `json:"id"`
	Index    int64  `json:"index"`
	By       string `json:"by"`
	Decision string `json:"decision"`
	Exit     *int   `json:"exit,omitempty"`
	Log      LogRef `json:"log"`
	Counts   bool   `json:"counts"`
}

// RepairView is one of a challenge's repair tasks, and its step once accepted.
type RepairView struct {
	Task    string `json:"task"`
	Created int64  `json:"created"`
	By      string `json:"by"`
	Status  string `json:"status"`
	// Step and Head are the repair's step in the repository, and Accepted the entry after which the steps held it,
	// while they do.
	Step     int    `json:"step,omitempty"`
	Head     string `json:"head,omitempty"`
	Accepted int64  `json:"accepted,omitempty"`
	// Reviewers are the members whose accept let the repair's step in, and ByParty the first of them who is a party
	// to the challenge, whose accept lapses the repair.
	Reviewers []string `json:"reviewers,omitempty"`
	ByParty   string   `json:"by_party,omitempty"`
	// Lapsed says why the repair lapsed, from LapsedRound, which reopened the challenge for another while it had
	// fewer than maxRepairs.
	Lapsed      string `json:"lapsed,omitempty"`
	LapsedRound uint64 `json:"lapsed_round,omitempty"`
	// Trailer is the OAS-Retracts trailer its commit carries, and Retracted whether this bridge found it on the
	// step's head in its copy of the repository; nil before it looked or when it couldn't.
	Trailer   string `json:"trailer"`
	Retracted *bool  `json:"retracted,omitempty"`
}

// ChallengeView is a challenge as this bridge read it from the log: the step and what it names (the file and the
// command, shell-quoted, are the challenger's text), who accepted the step, the verdicts, the parties, the repairs,
// and this member's own re-run and what it may do. Confirmed counts the confirmations that count and Needed those it
// takes, ChallengeK-1, the challenger standing behind it too. Status is open (short of them), repairing (a repair is
// due or open), reopened (its repair lapsed and another is due), lapsed (its last repair lapsed, maxRepairs of
// them), retracted (the last repair's step is in the repository, with the trailer), "repaired without the trailer",
// "repair accepted, trailer unchecked" (this bridge couldn't read the repair's head yet), or dropped (the step left
// the repository first).
type ChallengeView struct {
	ID        string        `json:"id"`
	Short     string        `json:"short"`
	Index     int64         `json:"index"`
	By        string        `json:"by"`
	Repo      string        `json:"repo"`
	Task      string        `json:"task"`
	Head      string        `json:"head"`
	Step      int           `json:"step"`
	Worker    string        `json:"worker"`
	Reviewers []string      `json:"reviewers,omitempty"`
	File      string        `json:"file"`
	Lines     [2]int        `json:"lines"`
	Command   string        `json:"command"`
	Exit      int           `json:"exit"`
	Log       LogRef        `json:"log"`
	Status    string        `json:"status"`
	Confirmed int           `json:"confirmed"`
	Needed    int           `json:"needed"`
	Opener    string        `json:"opener,omitempty"`
	Verdicts  []VerdictView `json:"verdicts,omitempty"`
	// Parties are the members whose principals are parties to the challenge, who don't review its repairs.
	Parties []string `json:"parties"`
	// Repairs are its repair tasks in log order, at most maxRepairs; the last one decides it.
	Repairs []RepairView `json:"repairs,omitempty"`
	// RepairTurn is whose bridge sends its next repair task now, while one is due.
	RepairTurn string `json:"repair_turn,omitempty"`
	// YourRun is this bridge's re-run. Its output is exactly the log a verdict from this member publishes.
	YourRun *CheckRun `json:"your_run,omitempty"`
	// You says what this member may do about it: judge it, wait for its bridge's re-run, or why its verdict wouldn't
	// count.
	You string `json:"you"`
}

// Challenges lists the challenges the log holds, newest last, at most limit (the newest), with what came of each: a
// repair accepted is checked for its trailer in the repository, unless this bridge already did.
func (b *Bridge) Challenges(ctx context.Context, limit int) []ChallengeView {
	b.mu.Lock()
	ids := b.challengeOrder
	if limit > 0 && len(ids) > limit {
		ids = ids[len(ids)-limit:]
	}
	out := make([]ChallengeView, 0, len(ids))
	for _, cid := range ids {
		out = append(out, b.challengeViewLocked(b.challenges[cid]))
	}
	b.mu.Unlock()
	for i := range out {
		v := &out[i]
		if len(v.Repairs) == 0 && (v.Status == "open" || v.Status == "repairing") {
			if run := b.challengeRun(v.ID); run != nil {
				v.YourRun = run
				if v.You == "" && (run.Status == CheckPassed || run.Status == CheckFailed || run.Status == CheckTimedOut) {
					v.You = "judge it with swarm_challenge_verdict: your bridge's re-run " + runEnd(run) + ". Either " +
						"verdict publishes your_run.output, exactly as shown here, as its log, which anyone who " +
						"reads the swarm can read"
				}
			}
			if v.You == "" {
				v.You = "your bridge re-runs it in the background and wakes you to judge it once the run ends"
			}
		}
		if n := len(v.Repairs); n > 0 && v.Status == "retracted" {
			r := &v.Repairs[n-1]
			if r.Retracted == nil {
				r.Retracted = b.trailerOnHead(ctx, v.Repo, r.Head, r.Trailer)
			}
			switch {
			case r.Retracted == nil:
				v.Status = "repair accepted, trailer unchecked"
			case !*r.Retracted:
				v.Status = "repaired without the trailer"
			}
		}
	}
	return out
}

func (b *Bridge) challengeViewLocked(c *challenge) ChallengeView {
	v := ChallengeView{ID: c.id, Short: ShortChallenge(c.id), Index: c.index, By: c.by, Repo: c.e.Repo,
		Task: c.e.Task, Head: c.e.Head, Step: c.step, Worker: c.worker, File: c.e.File,
		Lines: [2]int{c.e.Lines[0], c.e.Lines[1]}, Command: shellQuote(c.e.Command), Exit: *c.e.Exit,
		Log: LogRef{c.e.Log.Digest, c.e.Log.Size}, Confirmed: c.counted, Needed: ChallengeK - 1, Opener: c.opener,
		Reviewers: c.reviewers}
	v.Parties = append(v.Parties, c.by, c.worker)
	v.Parties = append(v.Parties, c.reviewers...)
	for _, x := range c.verdicts {
		if x.confirm {
			v.Parties = append(v.Parties, x.by)
		}
	}
	slices.Sort(v.Parties)
	v.Parties = slices.Compact(v.Parties)
	for _, x := range c.verdicts {
		d := "reject"
		if x.confirm {
			d = "confirm"
		}
		v.Verdicts = append(v.Verdicts, VerdictView{ID: x.id, Index: x.index, By: x.by, Decision: d, Exit: x.exit,
			Log: LogRef{x.log.Digest, x.log.Size}, Counts: x.counts})
	}
	trailer := RetractsTrailer + ": " + b.trailerValueLocked(c)
	for _, a := range c.repairs {
		r := RepairView{Task: a.task, Created: a.at, By: a.by, Step: a.fixStep, Head: a.fixHead, Accepted: a.accepted,
			Reviewers: a.fixReviewers, ByParty: a.byParty, Trailer: trailer}
		r.Lapsed, r.LapsedRound = b.lapsedLocked(a)
		if t := b.st.Tasks[a.task]; t != nil {
			r.Status = t.Status
		}
		if a.accepted != 0 && r.Lapsed == "" {
			switch b.trailerFoundLocked(c.id, a.fixHead) {
			case yes:
				r.Retracted = new(bool)
				*r.Retracted = true
			case no:
				r.Retracted = new(bool)
			}
		}
		v.Repairs = append(v.Repairs, r)
	}
	a := c.repairNow()
	lapsed := a != nil && v.Repairs[len(v.Repairs)-1].Lapsed != ""
	switch {
	case b.retractedLocked(c):
		v.Status = "retracted"
	case !b.stepHeldLocked(c):
		v.Status = "dropped"
	case lapsed && len(c.repairs) >= maxRepairs:
		v.Status = "lapsed"
	case lapsed:
		v.Status = "reopened"
	case c.opener != "":
		v.Status = "repairing"
	default:
		v.Status = "open"
	}
	if (v.Status == "repairing" && a == nil) || v.Status == "reopened" {
		v.RepairTurn = b.repairTurnLocked(c)
	}
	if a == nil && (v.Status == "open" || v.Status == "repairing") {
		if err := b.mayJudgeLocked(c, b.cfg.Agent); err != nil {
			v.You = "your verdict wouldn't count: " + err.Error()
		}
	}
	return v
}

// trailerOnHead says whether the commit head of repo carries trailer, from this bridge's copy, or nil when it can't
// read the commit.
func (b *Bridge) trailerOnHead(ctx context.Context, repo, head, trailer string) *bool {
	r, err := b.repo(repo)
	if err != nil || b.syncMirror(ctx, r) != nil {
		return nil
	}
	b.repoMu.Lock()
	defer b.repoMu.Unlock()
	out, err := b.git(ctx, b.mirrorDir(repo), "log", "-1", "--format=%(trailers:only,unfold)", head)
	if err != nil {
		return nil
	}
	key, want, _ := strings.Cut(trailer, ": ")
	got := slices.Equal(trailerValues(out, key), []string{want})
	return &got
}

// SandboxReady says why this machine's bridges can't run a command in the sandbox a check and a challenge's re-run
// get, or nil: where it can't, a bridge neither confirms nor rejects a challenge.
func SandboxReady() error {
	_, err := checkSandbox([]string{"true"}, os.TempDir(), os.TempDir(), false, nil)
	return err
}
