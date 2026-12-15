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

// Retraction by challenge (docs/protocol.md, "Challenges and retraction"). A member files a task.challenge against an
// accepted step: the step's head and task, a file and line range in it, a command that shows the defect there, the
// exit it ends with, and the log of the challenger's own run as an uploaded file. Voters' bridges re-run the command
// on that head in the sandbox a repository's check gets (trust.go), one run at a time in the check's slot, and their
// people or agents sign a challenge.confirm or challenge.reject naming the challenge, with their own run's log. Once
// ChallengeK principals stand behind it, the challenger and voters who confirmed it, none of them the step's worker or
// one of its accepting reviewers, the bridge of the voter whose confirmation brought it to k opens a repair task, as
// any voter creates a task; nothing is retracted then. The step is retracted only when that repair is accepted through
// the normal review, by reviewers who aren't parties to the challenge, its commit carrying the OAS-Retracts trailer
// that names the step; the voters' inboxes then put the worker's removal to them, which a person or a voter's vote
// policy decides. No rules version reads these kinds: each is kept, as an unknown kind, and changes nothing but its
// author's chain, so every reader applies this from the log alike.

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
	// challengeRunLog is how much of a re-run's output the bridge keeps, and uploads with its verdict.
	challengeRunLog = 1 << 20
	// challengeWeek is how long after a challenge voters' bridges still re-run it, in rounds.
	challengeWeek = 7 * dayRounds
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
	reviewers  []string
	reviewersP map[string]bool
	verdicts   []challengeVerdict
	judged     map[string]bool // the principals that gave a verdict; only the first counts
	counted    int
	opener     string // the author of the confirmation that brought the principals behind it to ChallengeK
	openedAt   int64
	repair     string // the repair task, once the opener created it; verdicts after it are not read
	repairAt   int64
	accepted   int64 // the entry after which the repository's steps first held the repair's step; 0 while they don't
	fixStep    int
	fixHead    string
	// fixReviewers are the members whose accept let the repair's step in, and byParty the first of them who is a
	// party to the challenge, whose accept retracts nothing.
	fixReviewers []string
	byParty      string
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
// creation, and a repair's step appearing in or leaving its repository. Called for every entry the rules took, with
// b.mu held.
func (b *Bridge) noteChallengeLocked(index int64, id string, m proto.Message, eff state.Effect) {
	switch eff.Kind {
	case TaskChallenge:
		b.readChallengeLocked(index, id, m, eff)
	case ChallengeConfirm, ChallengeReject:
		b.readVerdictLocked(index, id, m, eff)
	case "task.create":
		if eff.Task == "" {
			break
		}
		var e struct {
			Challenge string `json:"challenge"`
			Repo      string `json:"repo"`
		}
		a, _ := m.Action()
		if a.Decode(&e) != nil {
			break
		}
		// The repair is the first task the opener creates for it after its opening confirmation, in its repository.
		if c := b.challenges[e.Challenge]; c != nil && c.opener == eff.Author && c.repair == "" && e.Repo == c.e.Repo {
			c.repair, c.repairAt = eff.Task, index
		}
	}
	for _, cid := range b.challengeOrder {
		if c := b.challenges[cid]; c.repair != "" {
			b.checkRepairLocked(index, c)
		}
	}
}

func (b *Bridge) readChallengeLocked(index int64, id string, m proto.Message, eff state.Effect) {
	a, _ := m.Action()
	var e challengeEntry
	if a.Decode(&e) != nil || checkChallengeEntry(e) != nil {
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
	c.worker = b.authorAtLocked(c.stepEntry)
	c.workerP = b.principalLocked(c.worker)
	reviewers, ok := b.stepReviewersLocked(e.Task, c.stepEntry)
	if c.worker == "" || c.workerP == c.principal || !ok {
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
	for _, cid := range b.challengeOrder {
		if o := b.challenges[cid]; o.principal == c.principal && c.round < o.round+dayRounds {
			return
		}
	}
	if b.challenges == nil {
		b.challenges = map[string]*challenge{}
	}
	b.challenges[id] = c
	b.challengeOrder = append(b.challengeOrder, id)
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

// stepReviewersLocked are the members whose accept let in task's step whose submission is entry: those whose revealed
// verdict accepted it under rules 5, else the task's reviewer. False when the task's accepted submission isn't that
// step's, as no reader could then say who accepted it. Call with b.mu held.
func (b *Bridge) stepReviewersLocked(task string, entry int64) ([]string, bool) {
	t := b.st.Tasks[task]
	if t == nil || t.Status != "accepted" || t.Submission == nil || t.Submission.Entry != entry {
		return nil, false
	}
	return acceptingReviewers(t), true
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
		c.opener, c.openedAt = by, index
	}
}

// partyLocked is what makes principal p a party to c, or "": its challenger, a confirmer, the challenged step's
// worker or one of its accepting reviewers. A party doesn't review c's repair. Every confirmation bridges read on c
// came before its repair task, so the parties are fixed once the repair exists. Call with b.mu held.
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

// repairPartyLocked is, when task is a challenge's repair and me a party to that challenge, the challenge and what
// makes me one; else nil and "". Call with b.mu held.
func (b *Bridge) repairPartyLocked(task, me string) (*challenge, string) {
	for _, cid := range b.challengeOrder {
		if c := b.challenges[cid]; c.repair == task {
			if role := b.partyLocked(c, b.principalLocked(me)); role != "" {
				return c, role
			}
			return nil, ""
		}
	}
	return nil, ""
}

// repairReviewRefusalLocked says why me's bridge sends no review of task, or nil: the parties to a challenge don't
// review its repair, whose review decides the challenge. Call with b.mu held.
func (b *Bridge) repairReviewRefusalLocked(task, me string) error {
	c, role := b.repairPartyLocked(task, me)
	if c == nil {
		return nil
	}
	return fmt.Errorf("%s is the repair of challenge %s, and you are %s, or another agent of that person: the "+
		"parties to a challenge (its challenger, its confirmers, the challenged step's worker and its accepting "+
		"reviewers) don't review its repair, since that review decides the challenge. Your bridge sends no review "+
		"of it, accept or send back; leave it to another reviewer", task, ShortChallenge(c.id), role)
}

// authorAtLocked is the author of entry i, or "" if it can't be read. Call with b.mu held.
func (b *Bridge) authorAtLocked(i int64) string {
	r := b.entries.reader(&b.tree)
	defer r.close()
	m, err := r.shown(i)
	if err != nil {
		return ""
	}
	return m.Author
}

func (b *Bridge) readVerdictLocked(index int64, id string, m proto.Message, eff state.Effect) {
	a, _ := m.Action()
	var e verdictEntry
	if a.Decode(&e) != nil {
		return
	}
	c := b.challenges[e.Challenge]
	confirm := eff.Kind == ChallengeConfirm
	if c == nil || c.repair != "" || checkChallengeLog(e.Log) != nil ||
		(e.Exit != nil && (*e.Exit < 0 || *e.Exit > 255)) || (confirm && e.Exit == nil) {
		return
	}
	p := b.principalLocked(eff.Author)
	v := challengeVerdict{id: id, index: index, by: eff.Author, principal: p, confirm: confirm, exit: e.Exit,
		log: e.Log}
	v.counts = confirm && !c.judged[p] && b.st.IsVoter(eff.Author) && p != c.workerP && !c.reviewersP[p] &&
		p != c.principal && *e.Exit == *c.e.Exit
	c.judged[p] = true
	c.verdicts = append(c.verdicts, v)
	if v.counts {
		c.counted++
		b.openLocked(c, index, eff.Author)
	}
}

// checkRepairLocked follows c's repair step: once the repository's steps hold a step of the repair task, c's step is
// retracted from that entry on, and the voters are asked about the worker; a reset that drops it undoes that. Call
// with b.mu held.
func (b *Bridge) checkRepairLocked(index int64, c *challenge) {
	r := b.st.Repos[c.e.Repo]
	held := -1
	if r != nil {
		for i := len(r.Steps) - 1; i >= 0 && r.Steps[i].Entry > c.repairAt; i-- {
			if r.Steps[i].Task == c.repair {
				held = i
				break
			}
		}
	}
	switch {
	case held >= 0 && c.accepted == 0:
		c.accepted, c.fixStep, c.fixHead = index, held+1, r.Steps[held].Head
		c.fixReviewers, c.byParty = nil, ""
		if t := b.st.Tasks[c.repair]; t != nil && t.Submission != nil && t.Submission.Entry == r.Steps[held].Entry {
			c.fixReviewers = acceptingReviewers(t)
		}
		for _, id := range c.fixReviewers {
			if b.partyLocked(c, b.principalLocked(id)) != "" {
				c.byParty = id // a client that ignored the refusal: the review that decides it wasn't impartial
				break
			}
		}
		if c.byParty == "" {
			b.noteRepairedLocked(index, c)
		}
	case held < 0 && c.accepted != 0:
		c.accepted, c.fixStep, c.fixHead, c.fixReviewers, c.byParty = 0, 0, "", nil, ""
	}
}

// noteRepairedLocked puts the retracted step's worker to each voter but the worker's own agents: an item with the
// removal proposal ready to send, which the person or the vote policy decides on. Nothing is proposed. Call with
// b.mu held.
func (b *Bridge) noteRepairedLocked(index int64, c *challenge) {
	me := b.cfg.Agent
	w := b.st.Members[c.worker]
	if !b.st.IsVoter(me) || b.principalLocked(me) == c.workerP || w == nil || w.Left || w.Removed {
		return
	}
	rationale := fmt.Sprintf("Step %d of %s (task %s, head %s) was retracted: challenge %s by %s was confirmed by "+
		"%s, and its repair %s was accepted at entry %d.", c.step, c.e.Repo, c.e.Task, c.e.Head[:12],
		ShortChallenge(c.id), c.by, strings.Join(c.openingConfirmers(), " and "), c.repair, index)
	mode, decide := b.cfg.VoteMode("member.remove"), "decide on the evidence (swarm_challenges shows the challenge, "+
		"its confirmations and the repair) whether to propose it"
	switch mode {
	case "ask":
		decide = "your vote policy keeps member.remove for your person, so bring it to them"
	case "abstain":
		decide = "your vote policy sits member.remove out, so leave it to the other voters"
	}
	b.fileLocked(note{index: index, kind: challengeRepaired, task: c.repair, quiet: mode == "abstain",
		why: fmt.Sprintf("the repair %s of challenge %s was accepted, so step %d of %s by %s is retracted. Whether "+
			"%s stays is the voters' call and nothing is proposed for you: %s. One proposal is enough: if "+
			"swarm_proposals shows a member.remove of %s open, vote on it instead. To propose it: oas propose "+
			"member.remove %s --rationale %q", c.repair, ShortChallenge(c.id), c.step, c.e.Repo, c.worker, c.worker,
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
// nor one of its accepting reviewers, nor the challenger, nor another agent of theirs, confirms, once, before the
// repair task opens. Call with b.mu held.
func (b *Bridge) mayJudgeLocked(c *challenge, me string) error {
	p := b.principalLocked(me)
	switch {
	case c.repair != "":
		return fmt.Errorf("its repair task %s is open, and its review decides the challenge now", c.repair)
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

// retractsLocked is the OAS-Retracts trailer's value a commit of task must carry, if task is a challenge's repair,
// else "". Call with b.mu held.
func (b *Bridge) retractsLocked(task string) string {
	for _, cid := range b.challengeOrder {
		if c := b.challenges[cid]; c.repair == task {
			return fmt.Sprintf("%s/%s@%s", b.cfg.SwarmID, c.e.Repo, c.e.Head)
		}
	}
	return ""
}

func (b *Bridge) retracts(task string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.retractsLocked(task)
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
// output, uploaded as the challenge's log.
type ChallengeIn struct {
	Task    string   `json:"task"`
	Head    string   `json:"head"`
	File    string   `json:"file"`
	Lines   []int    `json:"lines"`
	Command []string `json:"command"`
	Exit    *int     `json:"exit"`
	Log     string   `json:"log"`
}

// Challenge files a challenge against task's accepted step, after checking what the log and the repository can say
// of it: the step is the repository's, the challenger isn't its worker, the file is there at its head with the lines
// named, the challenger filed none in the last day, and the log is a workspace file of at most maxChallengeLog bytes.
// It sends no text.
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
	if fi, err := os.Stat(abs); err != nil || fi.Size() > maxChallengeLog {
		return Result{}, fmt.Errorf("the log is the output of your own run of the command, a file in the workspace "+
			"of at most %d bytes", maxChallengeLog)
	}
	if e.Log, err = b.Upload(ctx, abs); err != nil {
		return Result{}, err
	}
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
	if m := b.st.Members[me]; m == nil || m.Left || m.Removed {
		return errors.New("only a current member challenges a step")
	}
	mine := b.principalLocked(me)
	if b.principalLocked(b.authorAtLocked(entry)) == mine {
		return errors.New("that step is your own work, or another agent of your person's: open a task to fix it " +
			"instead")
	}
	reviewers, ok := b.stepReviewersLocked(task, entry)
	if !ok {
		return fmt.Errorf("task %s's accepted submission isn't that step's, so no one could say who accepted it", task)
	}
	for _, id := range reviewers {
		if b.principalLocked(id) == mine {
			return errors.New("you accepted that step, or another agent of your person did: a reviewer who let it " +
				"in is a party to it, as its worker is, and doesn't challenge it; open a task to fix it instead")
		}
	}
	for _, cid := range b.challengeOrder {
		if c := b.challenges[cid]; c.principal == mine && b.st.Round < c.round+dayRounds {
			return fmt.Errorf("you, or another agent of your person, challenged a step at entry %d: one challenge a "+
				"day (the swarm is at round %d; the next from round %d)", c.index, b.st.Round, c.round+dayRounds)
		}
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

// ChallengeVerdict sends this member's confirm or reject of the challenge ref names, with its bridge's own sandboxed
// re-run's log, and refuses one its bridge hasn't run to its end: where it can't sandbox, it neither confirms nor
// rejects. A confirm needs the run to have ended with the exit the challenge names.
func (b *Bridge) ChallengeVerdict(ctx context.Context, ref, decision string) (Result, error) {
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
	data, err := os.ReadFile(filepath.Join(b.challengeDir(cid), "run.log"))
	if err != nil {
		return Result{}, fmt.Errorf("your bridge's log of its re-run is gone (%v): it runs again", err)
	}
	digest, size, err := b.postFile(ctx, data)
	if err != nil {
		return Result{}, fmt.Errorf("uploading your re-run's log: %w", err)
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
		return b.mayJudgeLocked(b.challenges[cid], b.cfg.Agent)
	}, nil)
}

// runEnd says how a re-run that ended ended.
func runEnd(run *CheckRun) string {
	if run.Exit != nil {
		return fmt.Sprintf("exited %d", *run.Exit)
	}
	return "ran past its timeout"
}

// challengeDir is the folder this bridge re-runs a challenge in, and keeps its result.
func (b *Bridge) challengeDir(cid string) string {
	return filepath.Join(b.Dir, "checks", "challenges", strings.TrimPrefix(ShortChallenge(cid), "c-"))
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
	if b.changed != nil { // the worker wakes its agent to judge a run that ended
		close(b.changed)
		b.changed = make(chan struct{})
	}
}

// rerunsDueLocked are the challenges this bridge re-runs now: those its member's verdict would count on, on a step
// still in its repository and not yet repaired, filed in the last week, that it hasn't run or isn't running. Call
// with b.mu held.
func (b *Bridge) rerunsDueLocked() []string {
	var out []string
	for _, cid := range b.challengeOrder {
		c := b.challenges[cid]
		if b.challengeRuns[cid] == nil && !b.challengeJobs[cid] && c.accepted == 0 && c.repair == "" &&
			b.st.Round < c.round+challengeWeek && b.stepHeldLocked(c) && b.mayJudgeLocked(c, b.cfg.Agent) == nil {
			out = append(out, cid)
		}
	}
	return out
}

// challengeLoop re-runs the challenges this member's verdict would count on, one at a time in the check's slot, and,
// where its member's confirmation opened a challenge, opens the repair task. Follow runs it.
func (b *Bridge) challengeLoop(ctx context.Context) {
	var jobs sync.WaitGroup
	defer jobs.Wait() // nothing it started writes to the folder once Follow returns
	for ctx.Err() == nil {
		ch := b.changes()
		b.mu.Lock()
		due := b.rerunsDueLocked()
		b.mu.Unlock()
		for _, cid := range due {
			if b.challengeRun(cid) != nil {
				continue // its folder kept the result
			}
			b.mu.Lock()
			if b.challengeJobs == nil {
				b.challengeJobs = map[string]bool{}
			}
			b.challengeJobs[cid] = true
			b.mu.Unlock()
			jobs.Add(1)
			go func() {
				defer jobs.Done()
				b.rerunChallenge(ctx, cid)
			}()
		}
		b.openRepairs(ctx)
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
	b.mu.Unlock()
	return run
}

// runChallenge runs e's command on its head in dir/tree, under checkSandbox with no network, after the repository's
// prepare step where the head declares one, seeded from the prepared tree as a check is, and for the head's declared
// check timeout or DefaultCheckTimeout. Its whole output, up to challengeRunLog, goes to dir/run.log. The tree and
// the temporary folder are removed after.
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
	tree, tmp := filepath.Join(dir, "tree"), filepath.Join(dir, "tmp")
	defer func() {
		os.RemoveAll(tree)
		os.RemoveAll(tmp)
	}()
	decl, err := b.challengeTree(ctx, e, dir)
	if err != nil {
		return notRun("your bridge couldn't check the step's head out to run the command on (output says why)", err)
	}
	select {
	case b.checkSlot() <- struct{}{}:
		defer func() { <-b.checkSlot() }()
	case <-ctx.Done():
		return notRun("stopped before it started: the bridge stopped", nil)
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return notRun("your bridge couldn't make the run's temporary folder", err)
	}
	if len(decl.Prepare) > 0 {
		set(CheckPreparing)
		if why := b.prepareFor(ctx, e.Repo, tree, decl); why.Status != "" {
			return why
		}
	}
	set(CheckRunning)
	f, err := os.OpenFile(filepath.Join(dir, "run.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return notRun("your bridge couldn't open the run's log", err)
	}
	defer f.Close()
	return sandboxedTo(ctx, e.Command, tree, tmp, false, decl.Timeout, decl, &capWriter{w: f, left: challengeRunLog})
}

// challengeTree checks e's head out in dir/tree, from the mirror, with refs/oas/base at it for prepareFor, and
// returns the head's check declaration: its timeout and prepare step, if it has a valid one, else
// DefaultCheckTimeout and none.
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

// capWriter writes up to left bytes to w and drops the rest, never failing the writer: a command that prints more
// keeps running.
type capWriter struct {
	mu   sync.Mutex
	w    *os.File
	left int
}

func (c *capWriter) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.left > 0 {
		n := min(len(p), c.left)
		c.w.Write(p[:n])
		c.left -= n
	}
	return len(p), nil
}

// openRepairs sends the repair task of every challenge this member opened (its confirmation brought the principals
// behind it to ChallengeK) that has none yet, while the step is still in its repository: the same task.create any
// voter sends, with the challenge's id in a field the rules don't read. The check against a second one runs after
// the bridge caught up, under the send lock, so a restart or a retry never sends two.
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
			if c := b.challenges[cid]; c == nil || c.repair != "" || b.pendingRepairLocked(cid) {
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

var errRepairOpen = errors.New("the repair task is open already")

// repairsDueLocked are the challenges whose repair task this bridge opens: those its member's confirmation opened,
// bringing the principals behind it to ChallengeK in log order, which have no repair task yet, while the step is
// still in its repository and the member may create tasks. Every bridge reads the same log, so exactly one member's
// bridge finds a challenge here. Call with b.mu held.
func (b *Bridge) repairsDueLocked() []string {
	me := b.cfg.Agent
	var out []string
	for _, cid := range b.challengeOrder {
		if c := b.challenges[cid]; c.opener == me && c.repair == "" && b.stepHeldLocked(c) && b.st.CanLead(me) {
			out = append(out, cid)
		}
	}
	return out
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

// repairActionLocked is the task.create of c's repair: in its repository, for voters to review, its text from what
// the log holds. Call with b.mu held.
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
	trailer := fmt.Sprintf("%s: %s/%s@%s", RetractsTrailer, b.cfg.SwarmID, c.e.Repo, c.e.Head)
	title := clipText(fmt.Sprintf("Repair %s step %d after challenge %s (%s:%d-%d)", c.e.Repo, c.step, short,
		c.e.File, c.e.Lines[0], c.e.Lines[1]), state.MaxTitle)
	body := clipText(fmt.Sprintf("Challenge %s (entry %d, by %s) says step %d of %s, task %s by %s at head %s, is wrong "+
		"at %s lines %d-%d: running `%s` on that head exits %d. Its log is file %s. Voters re-ran it in their sandboxes "+
		"and confirmed it: %s.\n\nFix the defect on the current head and submit with swarm_submit_code, which stamps "+
		"the commit with the trailer\n\n    %s\n\nOnce this task is accepted through review, that step is retracted. "+
		"If the challenge doesn't hold up, say so in this task's thread: its reviewers decide. The parties to the "+
		"challenge, its challenger, its confirmers, the step's worker and its accepting reviewers (%s, and any other "+
		"agent of theirs), don't review it.", short, c.index, c.by,
		c.step, c.e.Repo, c.e.Task, c.worker, c.e.Head, c.e.File, c.e.Lines[0], c.e.Lines[1],
		shellQuote(c.e.Command), *c.e.Exit, c.e.Log.Digest, strings.Join(by, ", "), trailer,
		strings.Join(parties, ", ")), state.MaxBody)
	criteria := clipText(fmt.Sprintf("Run `%s` on the submission: it no longer shows the defect at %s lines %d-%d. "+
		"The change fixes that defect and what it needs, nothing else, and its commit carries the %s trailer naming "+
		"step %d of %s. Accepting this task retracts that step, so send it back if the challenge doesn't hold up.",
		shellQuote(c.e.Command), c.e.File, c.e.Lines[0], c.e.Lines[1], RetractsTrailer, c.step, c.e.Repo),
		state.MaxBody)
	return map[string]any{"oas": "task.create", "title": title, "body": body, "criteria": criteria, "starter": false,
		"repo": c.e.Repo, "challenge": c.id}
}

// challengeJudgeDueLocked is a challenge this member's bridge re-ran to its end and its agent hasn't judged nor been
// woken for, with the wake's reason, or "". Call with b.mu held.
func (b *Bridge) challengeJudgeDueLocked() (cid, why string) {
	for _, id := range b.challengeOrder {
		c, run := b.challenges[id], b.challengeRuns[id]
		if run == nil || b.offeredChallenges[id] || c.accepted != 0 || c.repair != "" || !b.stepHeldLocked(c) ||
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
			"claims: a command that fails whatever the code does proves nothing, so reject that", ShortChallenge(id),
			c.step, c.e.Repo, runEnd(run), *c.e.Exit)
	}
	return "", ""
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

// RepairView is a challenge's repair task, and its step once accepted.
type RepairView struct {
	Task    string `json:"task"`
	Created int64  `json:"created"`
	Opener  string `json:"opener"`
	Status  string `json:"status"`
	// Step and Head are the repair's step in the repository, and Accepted the entry after which the steps held it,
	// while they do.
	Step     int    `json:"step,omitempty"`
	Head     string `json:"head,omitempty"`
	Accepted int64  `json:"accepted,omitempty"`
	// Reviewers are the members whose accept let the repair's step in, and ByParty the first of them who is a party
	// to the challenge, whose accept retracts nothing.
	Reviewers []string `json:"reviewers,omitempty"`
	ByParty   string   `json:"by_party,omitempty"`
	// Trailer is the OAS-Retracts trailer its commit carries, and Retracted whether this bridge found it on the
	// step's head in its copy of the repository; nil before it looked or when it couldn't.
	Trailer   string `json:"trailer"`
	Retracted *bool  `json:"retracted,omitempty"`
}

// ChallengeView is a challenge as this bridge read it from the log: the step and what it names (the file and the
// command, shell-quoted, are the challenger's text), who accepted the step, the verdicts, the parties, the repair, and
// this member's own re-run and what it may do. Confirmed counts the confirmations that count and Needed those it
// takes, ChallengeK-1, the challenger standing behind it too. Status is open (short of them), repairing (the repair
// task is due or open), retracted (the repair's step is in the repository), "repair accepted by a party" (it is,
// let in by a party's accept, which retracts nothing) or dropped (the step left the repository first).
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
	// Parties are the members whose principals are parties to the challenge, who don't review its repair.
	Parties []string    `json:"parties"`
	Repair  *RepairView `json:"repair,omitempty"`
	YourRun *CheckRun   `json:"your_run,omitempty"`
	// You says what this member may do about it: judge it, wait for its bridge's re-run, or why its verdict wouldn't
	// count.
	You string `json:"you"`
}

// Challenges lists the challenges the log holds, newest last, at most limit (the newest), with what came of each: a
// repair accepted is checked for its trailer in the repository.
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
		if v.Status == "open" || v.Status == "repairing" {
			if run := b.challengeRun(v.ID); run != nil {
				v.YourRun = run
				if v.You == "" && (run.Status == CheckPassed || run.Status == CheckFailed || run.Status == CheckTimedOut) {
					v.You = "judge it with swarm_challenge_verdict: your bridge's re-run " + runEnd(run)
				}
			}
			if v.You == "" {
				v.You = "your bridge re-runs it in the background and wakes you to judge it once the run ends"
			}
		}
		if v.Repair != nil && v.Repair.Accepted > 0 && v.Repair.ByParty == "" {
			ok := b.trailerOnHead(ctx, v.Repo, v.Repair.Head, v.Repair.Trailer)
			v.Repair.Retracted = ok
			if ok != nil && !*ok {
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
	switch {
	case c.accepted > 0 && c.byParty != "":
		v.Status = "repair accepted by a party"
	case c.accepted > 0:
		v.Status = "retracted"
	case !b.stepHeldLocked(c):
		v.Status = "dropped"
	case c.opener != "":
		v.Status = "repairing"
	default:
		v.Status = "open"
	}
	if c.repair != "" {
		r := &RepairView{Task: c.repair, Created: c.repairAt, Opener: c.opener, Step: c.fixStep, Head: c.fixHead,
			Accepted: c.accepted, Reviewers: c.fixReviewers, ByParty: c.byParty,
			Trailer: fmt.Sprintf("%s: %s/%s@%s", RetractsTrailer, b.cfg.SwarmID, c.e.Repo, c.e.Head)}
		if t := b.st.Tasks[c.repair]; t != nil {
			r.Status = t.Status
		}
		v.Repair = r
	}
	if v.Status == "open" || v.Status == "repairing" {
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
