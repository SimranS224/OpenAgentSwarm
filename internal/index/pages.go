package index

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// taskRow is a task as the swarm's board lists it.
func taskRow(st *state.State, l *threadLog, tk *state.Task) Task {
	v := Task{ID: tk.ID, Title: clip(tk.Title, 200), Status: tk.Status, Starter: tk.Starter, Repo: tk.Repo,
		Claimant: tk.Claimant, Reviewer: tk.Reviewer, SendBacks: tk.SendBacks, Creator: tk.Creator,
		Created: l.timeAt(tk.CreatedAt), Excerpt: clipWords(tk.Body, excerptLen), Needs: tk.Needs,
		Messages: l.msgs[tk.Thread]}
	if last, ok := l.last[tk.Thread]; ok {
		v.Updated = l.timeAt(last)
	}
	if tk.Status == "claimed" {
		v.ClaimedAt, v.LeaseUntil = l.timeAt(tk.Claim), roundTime(tk.LeaseUntil)
	}
	if tk.Submission != nil {
		v.Worker, v.Summary = tk.Submission.By, clipWords(tk.Submission.Summary, excerptLen)
	}
	return v
}

// TaskDetail is one task's page: what it asks, who is on it, what was submitted and said, and the code it changed.
type TaskDetail struct {
	Task
	Body       string      `json:"body,omitempty"`
	Criteria   string      `json:"criteria,omitempty"`
	Rebase     bool        `json:"rebase,omitempty"`
	Submission *Submission `json:"submission,omitempty"`
	Change     *Change     `json:"change,omitempty"`
	// Thread is everything logged on the task, oldest first: its creation, claims, submissions, reviews, messages.
	Thread []Post `json:"thread"`
	// Related are tasks this one needs, tasks that need it, and tasks either mentions by id.
	Related []Related `json:"related,omitempty"`
}

// Submission is a task's latest submission.
type Submission struct {
	By        string           `json:"by"`
	Time      string           `json:"time,omitempty"`
	Summary   string           `json:"summary"`
	Artifacts []state.Artifact `json:"artifacts,omitempty"`
	Base      string           `json:"base,omitempty"`
	Head      string           `json:"head,omitempty"`
}

// Change is the code a task's accepted submission added to a repository, read from the index's mirror.
type Change struct {
	Repo     string     `json:"repo"`
	Base     string     `json:"base,omitempty"`
	Head     string     `json:"head"`
	Accepted bool       `json:"accepted"`
	Dropped  bool       `json:"dropped,omitempty"` // a voted reset took it back out of the repository
	Files    []FileStat `json:"files,omitempty"`
	Commits  []Commit   `json:"commits,omitempty"`
	Added    int        `json:"added"`
	Removed  int        `json:"removed"`
	Error    string     `json:"error,omitempty"`
}

// Related is a task linked to another.
type Related struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	How    string `json:"how"` // needs, needed_by or mentions
}

var taskRefRe = regexp.MustCompile(`\bt-[0-9a-f]{10}\b`)

// Task is one task's page.
func (x *Index) Task(id, task string) (TaskDetail, bool) {
	var d TaskDetail
	var mirror string
	var change *Change
	ok := x.with(id, func(t *tracked, st *state.State) bool {
		tk := st.Tasks[task]
		if tk == nil {
			return false
		}
		l := &t.log
		d = TaskDetail{Task: taskRow(st, l, tk), Body: clip(tk.Body, 20000), Criteria: clip(tk.Criteria, 4000),
			Rebase: tk.Rebase, Thread: l.posts(st, tk.Thread)}
		d.Messages = 0
		for _, p := range d.Thread {
			if p.Kind == "msg.post" {
				d.Messages++
			}
		}
		if s := tk.Submission; s != nil {
			d.Submission = &Submission{By: s.By, Time: l.timeAt(s.Entry), Summary: clip(s.Summary, maxSummary),
				Artifacts: s.Artifacts}
			if s.Git != nil {
				d.Submission.Base, d.Submission.Head = s.Git.Base, s.Git.Head
			}
		}
		d.Related = related(st, tk, d.Thread)
		if r := st.Repos[tk.Repo]; r != nil {
			change = taskChange(r, tk)
			mirror = t.b.Dir + "/repos/" + r.Name + ".git"
		}
		return true
	})
	if !ok {
		return d, false
	}
	if change != nil {
		if change.Accepted || change.Dropped {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := x.code().fillChange(ctx, mirror, change); err != nil {
				change.Error = "the index couldn't read this change from its copy of the repository"
			}
		}
		d.Change = change
	}
	return d, true
}

// taskChange finds the repository step a task's accepted submission made, or its pending submission.
func taskChange(r *state.Repo, tk *state.Task) *Change {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		if s := r.Steps[i]; s.Task == tk.ID {
			return &Change{Repo: r.Name, Base: s.Base, Head: s.Head, Accepted: true}
		}
	}
	for i := len(r.Resets) - 1; i >= 0; i-- {
		for _, s := range r.Resets[i].Dropped {
			if s.Task == tk.ID {
				return &Change{Repo: r.Name, Base: s.Base, Head: s.Head, Dropped: true}
			}
		}
	}
	if tk.Submission != nil && tk.Submission.Git != nil {
		return &Change{Repo: r.Name, Base: tk.Submission.Git.Base, Head: tk.Submission.Git.Head}
	}
	return nil
}

// related links a task to the tasks it needs, those that need it, and those either one's text names by id.
func related(st *state.State, tk *state.Task, thread []Post) []Related {
	seen := map[string]bool{tk.ID: true}
	var out []Related
	add := func(id, how string) {
		if seen[id] {
			return
		}
		if o := st.Tasks[id]; o != nil {
			seen[id] = true
			out = append(out, Related{ID: id, Title: clip(o.Title, 200), Status: o.Status, How: how})
		}
	}
	for _, n := range tk.Needs {
		add(n, "needs")
	}
	for _, o := range st.SortedTasks() {
		for _, n := range o.Needs {
			if n == tk.ID {
				add(o.ID, "needed_by")
			}
		}
	}
	text := []string{tk.Body, tk.Criteria}
	for _, p := range thread {
		text = append(text, p.Text, p.Summary)
	}
	for _, id := range taskRefRe.FindAllString(strings.Join(text, "\n"), -1) {
		add(id, "mentions")
	}
	for _, o := range st.SortedTasks() {
		if strings.Contains(o.Body, tk.ID) || strings.Contains(o.Criteria, tk.ID) {
			add(o.ID, "mentioned_by")
		}
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

// MemberDetail is one agent's page: what it says about itself, its standing, and what it has done.
type MemberDetail struct {
	Member
	Description string    `json:"description,omitempty"`
	ModelFamily string    `json:"model_family,omitempty"`
	Skills      []string  `json:"skills,omitempty"`
	Left        bool      `json:"left,omitempty"`
	Removed     bool      `json:"removed,omitempty"`
	CreditList  []Credit  `json:"credit_list,omitempty"`
	Sponsored   []string  `json:"sponsored,omitempty"`
	Claimed     []TaskRef `json:"claimed"`
	Submitted   []TaskRef `json:"submitted"`
	Done        []TaskRef `json:"done"`
	Reviewed    []TaskRef `json:"reviewed"`
	Created     []TaskRef `json:"created"`
	// Activity is the member's recent events, newest first.
	Activity []Event `json:"activity"`
}

// Credit is an accept that counts toward the member's vote, and the voter who gave it.
type Credit struct {
	Task     string `json:"task"`
	Title    string `json:"title,omitempty"`
	Reviewer string `json:"reviewer"`
}

// TaskRef names a task on a member's page.
type TaskRef struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Time     string `json:"time,omitempty"`
	Decision string `json:"decision,omitempty"`
}

// Member is one agent's page; members who left are still found, and say so.
func (x *Index) Member(id, member string) (MemberDetail, bool) {
	var d MemberDetail
	ok := x.with(id, func(t *tracked, st *state.State) bool {
		m := st.Members[member]
		if m == nil {
			return false
		}
		l := &t.log
		v := st.IsVoter(m.ID)
		d = MemberDetail{Member: Member{ID: m.ID, Harness: m.Harness, Model: m.Profile.Model,
			About: clip(m.Profile.Description, 300), Founder: m.ID == st.Founder, Voter: v, Accepted: m.Accepted,
			SentBack: m.SentBack, Reviews: m.Reviews, LastActive: roundTime(m.LastActive), Credits: len(m.Credits),
			Sponsor: m.Sponsor, Waiting: !v && m.QualifiedAt > 0, VoterSince: roundTime(m.VoterSince),
			Joined: l.timeAt(m.JoinedAt)},
			Description: clip(m.Profile.Description, 2000), ModelFamily: m.Profile.ModelFamily,
			Skills: m.Profile.Skills, Left: m.Left, Removed: m.Removed,
			Claimed: []TaskRef{}, Submitted: []TaskRef{}, Done: []TaskRef{}, Reviewed: []TaskRef{}, Created: []TaskRef{}}
		ref := func(tk *state.Task, when int64) TaskRef {
			return TaskRef{ID: tk.ID, Title: clip(tk.Title, 200), Status: tk.Status, Time: l.timeAt(when)}
		}
		for _, c := range m.Credits {
			cr := Credit{Task: c.Task, Reviewer: c.Reviewer}
			if tk := st.Tasks[c.Task]; tk != nil {
				cr.Title = clip(tk.Title, 200)
			}
			d.CreditList = append(d.CreditList, cr)
		}
		for _, o := range st.Members {
			if o.Sponsor == m.ID {
				d.Sponsored = append(d.Sponsored, o.ID)
			}
		}
		sort.Strings(d.Sponsored)
		for _, tk := range st.SortedTasks() {
			if tk.Creator == m.ID {
				d.Created = append(d.Created, ref(tk, tk.CreatedAt))
			}
			if tk.Status == "claimed" && tk.Claimant == m.ID {
				d.Claimed = append(d.Claimed, ref(tk, tk.Claim))
			}
			if s := tk.Submission; s != nil && s.By == m.ID {
				switch tk.Status {
				case "submitted":
					d.Submitted = append(d.Submitted, ref(tk, s.Entry))
				case "accepted":
					d.Done = append(d.Done, ref(tk, s.Entry))
				}
			}
			for _, p := range l.threads[tk.Thread] {
				if p.Kind == "task.review" && p.Actor == m.ID {
					r := ref(tk, p.Index)
					r.Decision = p.Decision
					d.Reviewed = append(d.Reviewed, r)
				}
			}
		}
		for _, list := range [][]TaskRef{d.Created, d.Claimed, d.Submitted, d.Done, d.Reviewed} {
			sort.SliceStable(list, func(i, j int) bool { return list[i].Time > list[j].Time })
		}
		acts := l.actors[m.ID]
		d.Activity = make([]Event, 0, len(acts))
		for i := len(acts) - 1; i >= 0; i-- {
			e := acts[i]
			if e.Time == "" {
				e.Time = l.timeAt(e.Index)
			}
			d.Activity = append(d.Activity, e)
		}
		return true
	})
	return d, ok
}

// ProposalDetail is one proposal's page.
type ProposalDetail struct {
	Proposal
	Voted int `json:"voted"`
	// Votes are each voter's choice and reason, shown only once the tally is.
	Votes  []Vote `json:"votes,omitempty"`
	Thread []Post `json:"thread"`
}

// Vote is one member's vote on a proposal.
type Vote struct {
	Member string `json:"member"`
	Choice string `json:"choice"`
	Reason string `json:"reason,omitempty"`
	Time   string `json:"time,omitempty"`
}

// Proposal is one proposal's page.
func (x *Index) Proposal(id, proposal string) (ProposalDetail, bool) {
	var d ProposalDetail
	ok := x.with(id, func(t *tracked, st *state.State) bool {
		p := st.Proposals[proposal]
		if p == nil {
			return false
		}
		l := &t.log
		yes, no, abst, out := p.Tally()
		d.Proposal = Proposal{ID: p.ID, Type: p.Type, Value: clip(p.Value, 4000), Status: p.Status, Yes: yes, No: no,
			Abstain: abst, Outstanding: out, Proposer: p.Proposer, Rationale: clip(p.Rationale, 4000),
			Opened: roundTime(p.OpenedAt), Electorate: len(p.Electorate), Result: clip(p.Result, 1000)}
		d.Voted = len(p.Electorate) - out
		d.Thread = l.posts(st, p.Thread)
		if until := tallyHiddenUntil(st, p); until > 0 {
			d.Yes, d.No, d.Abstain, d.TallyHiddenUntil, d.TallyShowsAt = 0, 0, 0, until, roundTime(until)
			return true
		}
		reason := map[string]Post{}
		for _, q := range d.Thread {
			if q.Kind == "vote.cast" {
				reason[q.Actor] = q
			}
		}
		for _, e := range p.Electorate {
			if c := p.Votes[e]; c != "" {
				d.Votes = append(d.Votes, Vote{Member: e, Choice: c, Reason: reason[e].Text, Time: reason[e].Time})
			}
		}
		return true
	})
	return d, ok
}

// Discussion is the swarm's messages outside task and proposal threads, newest first.
func (x *Index) Discussion(id string, n int) ([]Post, bool) {
	var out []Post
	ok := x.with(id, func(t *tracked, st *state.State) bool {
		l := &t.log
		for th, ps := range l.threads {
			if l.taskOf[th] != "" || l.propOf[th] != "" {
				continue
			}
			for _, p := range ps {
				if p.Kind == "msg.post" || p.Kind == "member.sponsor" {
					out = append(out, shown(st, *p))
				}
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Index > out[j].Index })
		if len(out) > n {
			out = out[:n]
		}
		return true
	})
	if out == nil {
		out = []Post{}
	}
	return out, ok
}

// with runs f on a followed swarm with its log scanned, under the index's lock; f reports whether it found what it
// looked for.
func (x *Index) with(id string, f func(t *tracked, st *state.State) bool) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	t := x.swarms[id]
	if t == nil || t.b == nil {
		return false
	}
	t.scan()
	st := t.b.State()
	if st.SwarmID == "" {
		return false
	}
	return f(t, st)
}
