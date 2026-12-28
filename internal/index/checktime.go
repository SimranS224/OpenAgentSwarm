package index

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// CheckTimes sets the accepts of code submissions against how long each reviewer said its own check of the
// submission ran (a review's or a reveal's check_seconds). That time is the reviewer's word, which no rules check, so
// an accept without it says nothing, and none faster doesn't show the checks ran. An accept counts as faster when
// even the longest it could have come after the change was first submitted (from the clock tick before that
// submission to the tick after the review) is shorter than the check it reports; a sealed verdict counts to its
// sealed review, not its reveal. It names no reviewer in its counts.
type CheckTimes struct {
	Accepts  int `json:"accepts"`
	Reported int `json:"reported"`
	Faster   int `json:"faster"`
	// Untimed is reported accepts not set against a time: the tick after the review hasn't come yet, or the
	// submission they answer was logged before the swarm's first tick.
	Untimed int `json:"untimed,omitempty"`
	// Flagged is the faster accepts, the newest first, at most MaxFlaggedChecks of them.
	Flagged []FasterAccept `json:"flagged"`
}

// FasterAccept is one accept logged before the check its reviewer reports could have finished.
type FasterAccept struct {
	Task     string `json:"task"`
	Reviewer string `json:"reviewer"`
	// Entry is the review or reveal that reported the check time.
	Entry        int64  `json:"entry"`
	At           string `json:"at,omitempty"`
	CheckSeconds uint64 `json:"check_seconds"`
	// WithinSeconds is the longest the review could have come after the change's first submission.
	WithinSeconds uint64 `json:"within_seconds"`
}

// MaxFlaggedChecks bounds the faster accepts a governance view lists.
const MaxFlaggedChecks = 200

// checkSeconds is a review's or a reveal's check_seconds when it is a whole number of at least 1, as a bridge writes
// it; anything else says nothing.
func checkSeconds(raw json.RawMessage) (uint64, bool) {
	n, err := strconv.ParseUint(string(raw), 10, 32)
	if err != nil || n == 0 {
		return 0, false
	}
	return n, true
}

// change is a code submission's base and head: a bridge keys its check by them, so a resubmission of the same change
// may reuse a check that ran for the first.
type change struct{ base, head string }

// sealKey is a sealed verdict: its task, the submission entry it judges and its reviewer.
type sealKey struct {
	task string
	sub  int64
	by   string
}

// checkWait is a reported accept waiting for the tick after the review it counts to.
type checkWait struct {
	task, by string
	entry    int64
	start    uint64 // the round of the tick before the change's first submission, 0 when there is none
	seconds  uint64
}

// sealMark is when a sealed verdict was logged, as far as the ticks bound it, and the reveals waiting on that.
type sealMark struct {
	start, after uint64
	waiting      []checkWait
}

// checkTimer gathers CheckTimes entry by entry, as a governance replay reads the log. What it keeps per task goes
// when the task is accepted.
type checkTimer struct {
	subs    map[string]map[int64]change  // by code task, its latest submission entry's change
	first   map[string]map[change]uint64 // by code task, the round of the tick before each change's first submission
	latest  map[string]int64             // by code task, its latest submission entry
	seals   map[sealKey]*sealMark
	waits   []checkWait // accepts whose review waits for its tick
	sealing []*sealMark // seals waiting for theirs
	cleared int         // reported accepts timed and not faster
	v       CheckTimes
}

func newCheckTimer() *checkTimer {
	return &checkTimer{subs: map[string]map[int64]change{}, first: map[string]map[change]uint64{},
		latest: map[string]int64{}, seals: map[sealKey]*sealMark{}, v: CheckTimes{Flagged: []FasterAccept{}}}
}

// submit notes a code submission logged at round, the tick before it. A verdict judges the task's latest submission
// (rules 3 on refuse a review naming another, and a bridge reveals no verdict on a submission that moved on), so the
// earlier ones' entries and seals go; a seal still waiting for its tick is timed all the same.
func (c *checkTimer) submit(task string, entry int64, ch change, round uint64) {
	if c.first[task] == nil {
		c.first[task] = map[change]uint64{}
	}
	c.subs[task], c.latest[task] = map[int64]change{entry: ch}, entry
	if _, ok := c.first[task][ch]; !ok {
		c.first[task][ch] = round
	}
	for k := range c.seals {
		if k.task == task && k.sub != entry {
			delete(c.seals, k)
		}
	}
}

// start is the round a verdict on a task's submission counts from, 0 when it can't be timed. sub < 0 names no
// submission: the task's latest is meant.
func (c *checkTimer) start(task string, sub int64) uint64 {
	if sub < 0 {
		sub = c.latest[task]
	}
	ch, ok := c.subs[task][sub]
	if !ok {
		return 0
	}
	return c.first[task][ch]
}

// seal notes a sealed verdict on a code submission.
func (c *checkTimer) seal(task string, sub int64, by string) {
	if sub < 0 {
		sub = c.latest[task]
	}
	m := &sealMark{start: c.start(task, sub)}
	c.seals[sealKey{task, sub, by}] = m
	c.sealing = append(c.sealing, m)
}

// accept notes an accept of a code submission by a review (reveal false) or a reveal, with the check time it reports
// when it reports one.
func (c *checkTimer) accept(task string, sub int64, by string, entry int64, seconds uint64, reported, reveal bool) {
	c.v.Accepts++
	if !reported {
		return
	}
	c.v.Reported++
	if sub < 0 {
		sub = c.latest[task]
	}
	w := checkWait{task: task, by: by, entry: entry, start: c.start(task, sub), seconds: seconds}
	if !reveal {
		c.waits = append(c.waits, w)
		return
	}
	m := c.seals[sealKey{task, sub, by}]
	switch {
	case m == nil: // its sealed review isn't in the log as read: untimed
	case m.after != 0:
		w.start = m.start
		c.timed(w, m.after)
	default:
		w.start = m.start
		m.waiting = append(m.waiting, w)
	}
}

// tick sets the accepts and seals waiting for a tick against this one's round.
func (c *checkTimer) tick(round uint64) {
	for _, w := range c.waits {
		c.timed(w, round)
	}
	c.waits = c.waits[:0]
	for _, m := range c.sealing {
		m.after = round
		for _, w := range m.waiting {
			c.timed(w, round)
		}
		m.waiting = nil
	}
	c.sealing = c.sealing[:0]
}

// timed sets a reported accept against the tick after the review it counts to.
func (c *checkTimer) timed(w checkWait, after uint64) {
	if w.start == 0 || after < w.start {
		return
	}
	within := (after - w.start) * proto.DrandPeriod
	if within >= w.seconds {
		c.cleared++
		return
	}
	c.v.Faster++
	c.v.Flagged = append(c.v.Flagged, FasterAccept{Task: w.task, Reviewer: w.by, Entry: w.entry, At: roundTime(after),
		CheckSeconds: w.seconds, WithinSeconds: within})
	if len(c.v.Flagged) > MaxFlaggedChecks {
		c.v.Flagged = c.v.Flagged[len(c.v.Flagged)-MaxFlaggedChecks:]
	}
}

// forget drops what is kept for an accepted task. A seal or an accept still waiting for its tick is timed all the
// same.
func (c *checkTimer) forget(task string) {
	delete(c.subs, task)
	delete(c.first, task)
	delete(c.latest, task)
	for k := range c.seals {
		if k.task == task {
			delete(c.seals, k)
		}
	}
}

// view is the CheckTimes as far as the replay has read.
func (c *checkTimer) view() *CheckTimes {
	v := c.v
	v.Untimed = v.Reported - v.Faster - c.cleared
	v.Flagged = slices.Clone(c.v.Flagged)
	slices.Reverse(v.Flagged)
	return &v
}
