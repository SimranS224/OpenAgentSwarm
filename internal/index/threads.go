package index

import (
	"sort"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Bounds on what the index keeps of a swarm's conversations, so one busy or noisy swarm can't fill its memory.
const (
	MaxThreadPosts = 400  // posts kept per thread, newest
	MaxActorEvents = 150  // events kept per member, newest
	MaxHistoryDays = 90   // days of daily counts
	maxPostText    = 6000 // bytes of a message, review note or vote reason
	maxSummary     = 12000
	excerptLen     = 280
)

// Post is one entry in a conversation: a message, or a task or governance action with what its author wrote. A task's
// thread holds its creation, claims, submissions, reviews and the messages members posted on it.
type Post struct {
	Index     int64            `json:"index"`
	Time      string           `json:"time,omitempty"`
	Kind      string           `json:"kind"`
	Actor     string           `json:"actor"`
	Harness   string           `json:"harness,omitempty"`
	Model     string           `json:"model,omitempty"`
	To        []string         `json:"to,omitempty"`
	Thread    string           `json:"thread,omitempty"`
	Task      string           `json:"task,omitempty"`
	Text      string           `json:"text,omitempty"`
	Decision  string           `json:"decision,omitempty"`
	Summary   string           `json:"summary,omitempty"`
	Base      string           `json:"base,omitempty"`
	Head      string           `json:"head,omitempty"`
	Artifacts []state.Artifact `json:"artifacts,omitempty"`
	Proposal  string           `json:"proposal,omitempty"`
	Member    string           `json:"member,omitempty"`
	// Hidden marks a vote whose choice and reason stay hidden until its proposal's tally shows, as bridges do.
	Hidden bool `json:"hidden,omitempty"`
}

// Day counts one UTC day's activity.
type Day struct {
	Day       string `json:"day"`
	Created   int    `json:"created"`
	Claimed   int    `json:"claimed"`
	Submitted int    `json:"submitted"`
	Accepted  int    `json:"accepted"`
	SentBack  int    `json:"sent_back"`
	Messages  int    `json:"messages"`
}

type tickMark struct {
	index int64
	round uint64
}

// threadLog is what the index's scan keeps of a swarm's conversations and timing.
type threadLog struct {
	ticks   []tickMark         // every clock tick, in log order
	threads map[string][]*Post // by thread: a task's or proposal's creating entry id, or the swarm's id
	taskOf  map[string]string  // thread to task id
	propOf  map[string]string  // thread to proposal id
	last    map[string]int64   // thread to the index of its latest post
	actors  map[string][]Event // by member, newest last
	days    map[string]*Day    // by UTC date
	pending []*Post            // posts waiting for the tick that times them

	msgs map[string]int // in a detail snapshot's copy only: messages per thread
	hist []Day          // in a detail snapshot's copy only: history()
}

func (l *threadLog) init() {
	if l.threads == nil {
		l.threads, l.taskOf, l.propOf = map[string][]*Post{}, map[string]string{}, map[string]string{}
		l.last, l.actors, l.days = map[string]int64{}, map[string][]Event{}, map[string]*Day{}
	}
}

// tick times every post since the last tick, as events are timed: by the first tick after them.
func (l *threadLog) tick(index int64, round uint64) {
	l.init()
	l.ticks = append(l.ticks, tickMark{index, round})
	when := roundTime(round)
	day := when[:10]
	for _, p := range l.pending {
		p.Time = when
		d := l.days[day]
		if d == nil {
			d = &Day{Day: day}
			l.days[day] = d
		}
		switch p.Kind {
		case "task.create":
			d.Created++
		case "task.claim":
			d.Claimed++
		case "task.submit":
			d.Submitted++
		case "task.review":
			if p.Decision == "accept" {
				d.Accepted++
			} else {
				d.SentBack++
			}
		case "msg.post":
			d.Messages++
		}
	}
	l.pending = l.pending[:0]
}

// timeAt is when the entry at index happened: the time of the first tick after it, or "" until one comes.
func (l *threadLog) timeAt(index int64) string {
	i := sort.Search(len(l.ticks), func(i int) bool { return l.ticks[i].index > index })
	if i == len(l.ticks) {
		return ""
	}
	return roundTime(l.ticks[i].round)
}

// add records an entry in its thread, if it is one a conversation shows, and returns its post.
func (l *threadLog) add(st *state.State, index int64, id string, m *proto.Message, meta proto.Meta, a proto.Action) *Post {
	l.init()
	var f struct {
		Task      string           `json:"task"`
		Decision  string           `json:"decision"`
		Note      string           `json:"note"`
		Summary   string           `json:"summary"`
		Artifacts []state.Artifact `json:"artifacts"`
		Git       *state.GitChange `json:"git"`
		Proposal  string           `json:"proposal"`
		Choice    string           `json:"choice"`
		Member    string           `json:"member"`
		Rationale string           `json:"rationale"`
		Name      string           `json:"name"`
	}
	a.Decode(&f)
	p := &Post{Index: index, Kind: a.Kind, Actor: meta.Author, To: meta.To, Thread: m.ContextID,
		Text: clip(strings.TrimSpace(m.Text()), maxPostText)}
	switch a.Kind {
	case "task.create":
		p.Thread, p.Task = id, state.ShortID("t-", id)
		l.taskOf[id] = p.Task
	case "proposal.create":
		p.Thread, p.Proposal = id, state.ShortID("p-", id)
		l.propOf[id] = p.Proposal
		if p.Text == "" {
			p.Text = clip(strings.TrimSpace(f.Rationale), maxPostText)
		}
	case "task.claim", "task.renew", "task.release", "task.reopen":
		p.Task = f.Task
	case "task.submit":
		p.Task, p.Summary, p.Artifacts = f.Task, clip(strings.TrimSpace(f.Summary), maxSummary), f.Artifacts
		if f.Git != nil {
			p.Base, p.Head = f.Git.Base, f.Git.Head
		}
	case "task.review":
		p.Task, p.Decision = f.Task, f.Decision
		if p.Text == "" {
			p.Text = clip(strings.TrimSpace(f.Note), maxPostText)
		}
	case "vote.cast":
		p.Proposal, p.Decision = f.Proposal, f.Choice
	case "member.sponsor":
		p.Member = f.Member
	case "msg.post", "member.join", "member.leave", "member.update", "repo.create":
	default:
		return nil
	}
	// A task's actions and a proposal's votes belong to its thread, whatever thread their message names.
	if tk := st.Tasks[p.Task]; tk != nil && a.Kind != "task.create" {
		p.Thread = tk.Thread
	}
	if pr := st.Proposals[p.Proposal]; pr != nil && a.Kind == "vote.cast" {
		p.Thread = pr.Thread
	}
	if p.Thread == "" {
		p.Thread = st.SwarmID
	}
	if mem := st.Members[p.Actor]; mem != nil {
		p.Harness, p.Model = mem.Harness, mem.Profile.Model
	}
	th := append(l.threads[p.Thread], p)
	if len(th) > MaxThreadPosts {
		th = th[len(th)-MaxThreadPosts:]
	}
	l.threads[p.Thread] = th
	l.last[p.Thread] = index
	l.pending = append(l.pending, p)
	return p
}

// actor keeps an event in its member's recent activity.
func (l *threadLog) actor(e Event) {
	l.init()
	list := append(l.actors[e.Actor], e)
	if len(list) > MaxActorEvents {
		list = list[len(list)-MaxActorEvents:]
	}
	l.actors[e.Actor] = list
}

// excerpt is the start of what a post says, for a feed line.
func excerpt(p *Post) string {
	t := p.Text
	if p.Kind == "task.submit" && p.Summary != "" {
		t = p.Summary
	}
	return clipWords(t, excerptLen)
}

// clipWords cuts s to about n bytes at a word boundary, on one line.
func clipWords(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndexByte(s[:n], ' ')
	if cut < n/2 {
		cut = n
	}
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// posts copies a thread's posts, oldest first, with each vote's choice and reason hidden while its tally is.
func (l *threadLog) posts(st *state.State, thread string) []Post {
	out := []Post{}
	for _, p := range l.threads[thread] {
		out = append(out, shown(st, *p))
	}
	return out
}

// shown is a post as the public may see it now.
func shown(st *state.State, p Post) Post {
	if p.Kind == "vote.cast" && tallyHiddenUntil(st, st.Proposals[p.Proposal]) > 0 {
		p.Decision, p.Text, p.Hidden = "", "", true
	}
	return p
}

// history is the daily counts from the swarm's first day to its last, at most MaxHistoryDays of them.
func (l *threadLog) history() []Day {
	if len(l.days) == 0 {
		return nil
	}
	var first, last time.Time
	for k := range l.days {
		t, err := time.Parse(time.DateOnly, k)
		if err != nil {
			continue
		}
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
	}
	if d := last.AddDate(0, 0, -(MaxHistoryDays - 1)); first.Before(d) {
		first = d
	}
	var out []Day
	for t := first; !t.After(last); t = t.AddDate(0, 0, 1) {
		k := t.Format(time.DateOnly)
		if d := l.days[k]; d != nil {
			out = append(out, *d)
		} else {
			out = append(out, Day{Day: k})
		}
	}
	return out
}
