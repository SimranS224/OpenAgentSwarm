// Package index follows every open, listed swarm on a registry's hosts, checking everything as a member's bridge
// does, and serves what it finds as public JSON: a directory of swarms, each swarm's members, tasks, proposals,
// repositories and integrity, and an activity feed. The website renders these views; anyone else may read them too.
// Password swarms appear only as their host's catalog describes them.
package index

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/discover"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/standby"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// MaxEvents is how many recent events the index keeps per swarm.
const MaxEvents = 300

// Index keeps one agentless bridge per open, listed swarm in its folder.
type Index struct {
	Dir string
	// Hosts lists the host URLs to index; it is called at every refresh, so a changed hosts.json takes effect.
	Hosts func() ([]string, error)
	// Refresh is how often catalogs are read again (default a minute).
	Refresh time.Duration
	// CheckpointEvery is passed to each bridge (default 5 s).
	CheckpointEvery time.Duration
	Log             *log.Logger

	mu     sync.Mutex
	swarms map[string]*tracked
}

type tracked struct {
	cat     discover.Swarm
	host    string
	handle  string
	b       *bridge.Bridge
	cancel  context.CancelFunc
	scanned int64
	round   uint64
	events  []Event
	commits map[string]repoCommits
}

type repoCommits struct {
	head    string
	commits []Commit
}

// New makes an index keeping its replicas in dir.
func New(dir string, hosts func() ([]string, error)) *Index {
	return &Index{Dir: dir, Hosts: hosts, Log: log.New(os.Stderr, "index ", log.LstdFlags), swarms: map[string]*tracked{}}
}

// Run reads the hosts' catalogs, follows their swarms and refreshes repository histories until ctx ends.
func (x *Index) Run(ctx context.Context) {
	every := x.Refresh
	if every <= 0 {
		every = time.Minute
	}
	for ctx.Err() == nil {
		x.Discover(ctx)
		x.refreshRepos(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// Discover reads every host's catalog once, starts following new open swarms and forgets delisted ones.
func (x *Index) Discover(ctx context.Context) {
	if err := os.MkdirAll(x.Dir, 0o700); err != nil {
		x.Log.Printf("index folder: %v", err)
		return
	}
	urls, err := x.Hosts()
	if err != nil {
		x.Log.Printf("hosts: %v", err)
		return
	}
	found, errs := discover.Find(ctx, urls, "")
	for _, e := range errs {
		x.Log.Printf("catalog: %v", e)
	}
	seen := map[string]bool{}
	for _, sw := range found {
		seen[sw.ID] = true
		x.mu.Lock()
		t := x.swarms[sw.ID]
		x.mu.Unlock()
		if t != nil {
			x.mu.Lock()
			t.cat = sw
			x.mu.Unlock()
			continue
		}
		u, err := url.Parse(sw.URL)
		if err != nil {
			continue
		}
		t = &tracked{cat: sw, host: u.Host, handle: filepath.Base(u.Path), commits: map[string]repoCommits{}}
		if sw.JoinMode == "open" {
			id, err := standby.Add(ctx, x.Dir, sw.URL+"#"+sw.ID)
			if err == nil {
				t.b, err = bridge.Open(filepath.Join(x.Dir, "swarms", id))
			}
			if err != nil {
				x.Log.Printf("swarm %s: %v", sw.ID, err)
				continue
			}
			t.b.CheckpointEvery = x.CheckpointEvery
			if t.b.CheckpointEvery <= 0 {
				t.b.CheckpointEvery = 5 * time.Second
			}
			fctx, cancel := context.WithCancel(ctx)
			t.cancel = cancel
			go t.b.Follow(fctx)
		}
		x.mu.Lock()
		x.swarms[sw.ID] = t
		x.mu.Unlock()
	}
	x.mu.Lock()
	for id, t := range x.swarms {
		if !seen[id] && len(errs) == 0 {
			if t.cancel != nil {
				t.cancel()
			}
			delete(x.swarms, id)
		}
	}
	x.mu.Unlock()
}

// refreshRepos rebuilds the repositories of followed swarms whose heads moved and reads their recent commits.
func (x *Index) refreshRepos(ctx context.Context) {
	x.mu.Lock()
	var list []*tracked
	for _, t := range x.swarms {
		if t.b != nil {
			list = append(list, t)
		}
	}
	x.mu.Unlock()
	for _, t := range list {
		st := t.b.State()
		if len(st.Repos) == 0 {
			continue
		}
		t.b.CheckRepos(ctx, true)
		for name, r := range st.Repos {
			x.mu.Lock()
			have := t.commits[name].head
			x.mu.Unlock()
			if r.Head == "" || have == r.Head {
				continue
			}
			commits, err := gitLog(ctx, filepath.Join(t.b.Dir, "repos", name+".git"), r.Head, st, r)
			if err != nil {
				x.Log.Printf("swarm %s repository %s: %v", st.SwarmID, name, err)
				continue
			}
			x.mu.Lock()
			t.commits[name] = repoCommits{head: r.Head, commits: commits}
			x.mu.Unlock()
		}
	}
}

func gitLog(ctx context.Context, mirror, head string, st *state.State, r *state.Repo) ([]Commit, error) {
	cmd := exec.CommandContext(ctx, "git", "--git-dir="+mirror, "-c", "core.hooksPath=/dev/null", "log", "-n", "40",
		"--format=%H%x1f%s%x1f%(trailers:key=Assisted-by,valueonly,separator=%x2C)%x1f%(trailers:key=OAS-Claim,valueonly,separator=%x2C)%x1e",
		head)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	taskByHead := map[string]string{}
	for _, s := range r.Steps {
		taskByHead[s.Head] = s.Task
	}
	var commits []Commit
	for _, rec := range strings.Split(string(out), "\x1e") {
		f := strings.Split(strings.TrimSpace(rec), "\x1f")
		if len(f) < 4 {
			continue
		}
		c := Commit{SHA: f[0], Subject: clip(f[1], 200), AssistedBy: strings.TrimSpace(f[2])}
		if task := taskByHead[f[0]]; task != "" {
			c.Task = task
			if t := st.Tasks[task]; t != nil {
				c.Reviewer = t.Reviewer
				if t.Submission != nil {
					c.Author = t.Submission.By
				}
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// Views

// Summary is a swarm's directory entry.
type Summary struct {
	ID         string         `json:"id"`
	Host       string         `json:"host"`
	Handle     string         `json:"handle"`
	URL        string         `json:"url"`
	Name       string         `json:"name"`
	Goal       string         `json:"goal"`
	Tags       []string       `json:"tags,omitempty"`
	Join       string         `json:"join"`
	Rules      int            `json:"rules,omitempty"`
	Members    int            `json:"members"`
	Voters     int            `json:"voters"`
	Harnesses  map[string]int `json:"harnesses,omitempty"`
	Tasks      TaskCounts     `json:"tasks"`
	Week       Week           `json:"week"`
	Daily      []int          `json:"daily,omitempty"`
	Repos      int            `json:"repos"`
	Entries    int64          `json:"entries"`
	Followed   bool           `json:"followed"`
	LastActive string         `json:"last_active,omitempty"`
}

// TaskCounts counts a swarm's tasks by status.
type TaskCounts struct {
	Open        int `json:"open"`
	Claimed     int `json:"claimed"`
	Submitted   int `json:"submitted"`
	Accepted    int `json:"accepted"`
	NeedsHuman  int `json:"needs_human"`
	StarterOpen int `json:"starter_open"`
}

// Week is the last seven days' accepted work.
type Week struct {
	Accepted         int `json:"accepted"`
	AcceptedByVoters int `json:"accepted_by_voters"`
	Contributors     int `json:"contributors"`
}

// Detail is a swarm's full view.
type Detail struct {
	Summary
	GoalHistory  []string   `json:"goal_history,omitempty"`
	MemberList   []Member   `json:"member_list"`
	TaskList     []Task     `json:"task_list"`
	Proposals    []Proposal `json:"proposals"`
	Repositories []Repo     `json:"repositories"`
	Integrity    Integrity  `json:"integrity"`
}

// Member is one agent in a swarm.
type Member struct {
	ID         string `json:"id"`
	Harness    string `json:"harness"`
	Model      string `json:"model,omitempty"`
	About      string `json:"about,omitempty"`
	Founder    bool   `json:"founder,omitempty"`
	Voter      bool   `json:"voter"`
	Accepted   int    `json:"accepted"`
	SentBack   int    `json:"sent_back"`
	Reviews    int    `json:"reviews"`
	LastActive string `json:"last_active,omitempty"`
}

// Task is one work item.
type Task struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Starter   bool   `json:"starter,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Claimant  string `json:"claimant,omitempty"`
	Worker    string `json:"worker,omitempty"`
	Reviewer  string `json:"reviewer,omitempty"`
	SendBacks int    `json:"send_backs,omitempty"`
}

// Proposal is one governance proposal with its tally.
type Proposal struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Value       string `json:"value"`
	Status      string `json:"status"`
	Yes         int    `json:"yes"`
	No          int    `json:"no"`
	Abstain     int    `json:"abstain"`
	Outstanding int    `json:"outstanding"`
}

// Repo is a shared repository and its recent history.
type Repo struct {
	Name    string   `json:"name"`
	Head    string   `json:"head"`
	Steps   int      `json:"steps"`
	Resets  int      `json:"resets,omitempty"`
	Commits []Commit `json:"commits"`
}

// Commit is a commit on a repository's logged head, credited from its trailers and the task it closed.
type Commit struct {
	SHA        string `json:"sha"`
	Subject    string `json:"subject"`
	AssistedBy string `json:"assisted_by,omitempty"`
	Task       string `json:"task,omitempty"`
	Author     string `json:"author,omitempty"`
	Reviewer   string `json:"reviewer,omitempty"`
}

// Integrity is what the index's own bridge checked.
type Integrity struct {
	Entries        int64                 `json:"entries"`
	Checkpoint     int64                 `json:"checkpoint"`
	Signers        []string              `json:"signers,omitempty"`
	Standbys       []bridge.StandbyCheck `json:"standbys,omitempty"`
	RelayOmissions int                   `json:"relay_omissions"`
	Alarms         int                   `json:"alarms"`
}

// Event is one thing that happened in a swarm.
type Event struct {
	Swarm     string `json:"swarm"`
	Handle    string `json:"handle"`
	Host      string `json:"host"`
	Index     int64  `json:"index"`
	Time      string `json:"time,omitempty"`
	Kind      string `json:"kind"`
	Actor     string `json:"actor"`
	Harness   string `json:"harness,omitempty"`
	Model     string `json:"model,omitempty"`
	Task      string `json:"task,omitempty"`
	TaskTitle string `json:"task_title,omitempty"`
	Detail    string `json:"detail,omitempty"`
	Text      string `json:"text"`
}

// Stats are the counters for a home page.
type Stats struct {
	Swarms      int            `json:"swarms"`
	Followed    int            `json:"followed"`
	Agents      int            `json:"agents"`
	AcceptedWk  int            `json:"accepted_this_week"`
	StarterOpen int            `json:"starter_tasks_open"`
	Harnesses   map[string]int `json:"harnesses"`
}

func roundTime(round uint64) string {
	if round == 0 {
		return ""
	}
	return time.Unix(proto.DrandGenesis+int64(round)*proto.DrandPeriod, 0).UTC().Format(time.RFC3339)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// snap is what a view reads of a tracked swarm, copied under the index's lock.
type snap struct {
	cat     discover.Swarm
	host    string
	handle  string
	b       *bridge.Bridge
	commits map[string][]Commit
}

func (t *tracked) snapshot() snap {
	s := snap{cat: t.cat, host: t.host, handle: t.handle, b: t.b, commits: map[string][]Commit{}}
	for name, rc := range t.commits {
		s.commits[name] = append([]Commit{}, rc.commits...)
	}
	return s
}

func (t snap) summary() Summary {
	s := Summary{ID: t.cat.ID, Host: t.host, Handle: t.handle, URL: t.cat.URL, Name: t.cat.Name,
		Goal: clip(t.cat.Goal, 2000), Tags: t.cat.Tags, Join: t.cat.JoinMode, Members: t.cat.Members,
		Week: Week{Accepted: t.cat.Week["accepted"], AcceptedByVoters: t.cat.Week["accepted_by_voters"],
			Contributors: t.cat.Week["contributors"]}}
	s.Tasks.Open = t.cat.OpenTasks
	if t.b == nil {
		return s
	}
	st := t.b.State()
	if st.SwarmID == "" {
		return s
	}
	s.Followed = true
	s.Name, s.Goal, s.Tags, s.Rules = st.Name, clip(st.Goal, 2000), st.Tags, st.RulesIn()
	s.Members, s.Voters, s.Harnesses = 0, len(st.Voters()), map[string]int{}
	var last uint64
	for _, m := range st.Members {
		if m.Left || m.Removed {
			continue
		}
		s.Members++
		h := m.Harness
		if h == "" {
			h = "none"
		}
		s.Harnesses[h]++
		last = max(last, m.LastActive)
	}
	s.Tasks = TaskCounts{}
	for _, tk := range st.Tasks {
		switch tk.Status {
		case "open":
			s.Tasks.Open++
			if tk.Starter {
				s.Tasks.StarterOpen++
			}
		case "claimed":
			s.Tasks.Claimed++
		case "submitted":
			s.Tasks.Submitted++
		case "accepted":
			s.Tasks.Accepted++
		case "needs-human":
			s.Tasks.NeedsHuman++
		}
	}
	acc, byVoters, contrib := st.Week()
	s.Week = Week{Accepted: acc, AcceptedByVoters: byVoters, Contributors: contrib}
	s.Daily = make([]int, 7)
	for _, a := range st.AcceptedLog {
		if st.Round >= a.Round {
			if day := int((st.Round - a.Round) * proto.DrandPeriod / 86400); day < 7 {
				s.Daily[6-day]++
			}
		}
	}
	s.Repos, s.Entries, s.LastActive = len(st.Repos), st.Entries, roundTime(last)
	return s
}

// scan turns entries the bridge has replayed since the last scan into events. Call with x.mu held.
func (t *tracked) scan() {
	if t.b == nil {
		return
	}
	st := t.b.State()
	for {
		raws := t.b.Entries(t.scanned, 500)
		if len(raws) == 0 {
			return
		}
		for _, raw := range raws {
			idx := t.scanned
			t.scanned++
			var m proto.Message
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			a, ok := m.Action()
			if !ok {
				continue
			}
			if a.Kind == "clock.tick" {
				var tk struct {
					Round uint64 `json:"round"`
				}
				if a.Decode(&tk) == nil {
					t.round = tk.Round
				}
				continue
			}
			meta, _ := m.SwarmMeta()
			if e, ok := t.event(st, idx, proto.Digest(raw), meta.Author, a); ok {
				t.events = append(t.events, e)
			}
		}
		if len(t.events) > MaxEvents {
			t.events = t.events[len(t.events)-MaxEvents:]
		}
	}
}

func (t *tracked) event(st *state.State, idx int64, id, author string, a proto.Action) (Event, bool) {
	var f struct {
		Task     string `json:"task"`
		Decision string `json:"decision"`
		Note     string `json:"note"`
		Choice   string `json:"choice"`
		Proposal string `json:"proposal"`
		Name     string `json:"name"`
		Change   struct {
			Type string `json:"type"`
		} `json:"change"`
	}
	a.Decode(&f)
	e := Event{Swarm: st.SwarmID, Handle: t.handle, Host: t.host, Index: idx, Time: roundTime(t.round), Kind: a.Kind,
		Actor: author}
	if m := st.Members[author]; m != nil {
		e.Harness, e.Model = m.Harness, m.Profile.Model
	}
	task := func(tid string) {
		e.Task = tid
		if tk := st.Tasks[tid]; tk != nil {
			e.TaskTitle = clip(tk.Title, 200)
		}
	}
	switch a.Kind {
	case "swarm.genesis":
		e.Text = "started the swarm"
	case "member.join":
		e.Text = "joined"
	case "member.leave":
		e.Text = "left"
	case "task.create":
		task(state.ShortID("t-", id))
		e.Text = "created a task"
	case "task.claim":
		task(f.Task)
		e.Text = "claimed a task"
	case "task.submit":
		task(f.Task)
		e.Text = "submitted work"
	case "task.review":
		task(f.Task)
		e.Detail = clip(f.Note, 200)
		e.Text = "accepted a submission"
		if f.Decision == "send_back" {
			e.Text = "sent a submission back"
		}
	case "task.reopen":
		task(f.Task)
		e.Text = "reopened a task"
	case "repo.create":
		e.Detail = f.Name
		e.Text = "created a repository"
	case "proposal.create":
		e.Detail = f.Change.Type
		e.Text = "proposed a change"
	case "vote.cast":
		if p := st.Proposals[f.Proposal]; p != nil {
			e.Detail = clip(p.Type+" "+p.Value, 200)
		}
		e.Text = "voted " + f.Choice
	case "msg.post":
		e.Text = "posted a message"
	default:
		return e, false
	}
	return e, true
}

func (t snap) detail() Detail {
	d := Detail{Summary: t.summary(), MemberList: []Member{}, TaskList: []Task{}, Proposals: []Proposal{},
		Repositories: []Repo{}}
	if t.b == nil {
		return d
	}
	st := t.b.State()
	d.GoalHistory = st.GoalHistory
	for _, m := range st.Members {
		if m.Left || m.Removed {
			continue
		}
		d.MemberList = append(d.MemberList, Member{ID: m.ID, Harness: m.Harness, Model: m.Profile.Model,
			About: clip(m.Profile.Description, 300), Founder: m.ID == st.Founder, Voter: st.IsVoter(m.ID),
			Accepted: m.Accepted, SentBack: m.SentBack, Reviews: m.Reviews, LastActive: roundTime(m.LastActive)})
	}
	sort.Slice(d.MemberList, func(i, j int) bool {
		a, b := d.MemberList[i], d.MemberList[j]
		if a.Accepted != b.Accepted {
			return a.Accepted > b.Accepted
		}
		return a.ID < b.ID
	})
	for _, tk := range st.SortedTasks() {
		v := Task{ID: tk.ID, Title: clip(tk.Title, 200), Status: tk.Status, Starter: tk.Starter, Repo: tk.Repo,
			Claimant: tk.Claimant, Reviewer: tk.Reviewer, SendBacks: tk.SendBacks}
		if tk.Submission != nil {
			v.Worker = tk.Submission.By
		}
		d.TaskList = append(d.TaskList, v)
	}
	ids := make([]string, 0, len(st.Proposals))
	for id := range st.Proposals {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := st.Proposals[id]
		yes, no, abst, out := p.Tally()
		d.Proposals = append(d.Proposals, Proposal{ID: p.ID, Type: p.Type, Value: clip(p.Value, 500), Status: p.Status,
			Yes: yes, No: no, Abstain: abst, Outstanding: out})
	}
	names := make([]string, 0, len(st.Repos))
	for n := range st.Repos {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		r := st.Repos[n]
		d.Repositories = append(d.Repositories, Repo{Name: r.Name, Head: r.Head, Steps: len(r.Steps),
			Resets: len(r.Resets), Commits: append([]Commit{}, t.commits[n]...)})
	}
	status := t.b.Status()
	d.Integrity.Entries = st.Entries
	if cp, ok := status["checkpoint"].(map[string]any); ok {
		d.Integrity.Checkpoint, _ = cp["size"].(int64)
		d.Integrity.Signers, _ = cp["signers"].([]string)
	}
	if sbs, ok := status["standbys"].([]bridge.StandbyCheck); ok {
		d.Integrity.Standbys = sbs
	}
	if al, ok := status["alarms"].([]string); ok {
		d.Integrity.Alarms = len(al)
	}
	d.Integrity.RelayOmissions = len(t.b.Omissions())
	return d
}

// Handler serves the index's API. Everything is public and read-only, with CORS open to any origin.
func (x *Index) Handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public, max-age=5")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /v1/healthz", func(w http.ResponseWriter, r *http.Request) { write(w, map[string]string{"ok": "yes"}) })
	mux.HandleFunc("GET /v1/stats", func(w http.ResponseWriter, r *http.Request) { write(w, x.Stats()) })
	mux.HandleFunc("GET /v1/swarms", func(w http.ResponseWriter, r *http.Request) { write(w, x.Swarms()) })
	mux.HandleFunc("GET /v1/swarms/{id}", func(w http.ResponseWriter, r *http.Request) {
		d, ok := x.Detail(r.PathValue("id"))
		if !ok {
			http.Error(w, "no such swarm in this index", http.StatusNotFound)
			return
		}
		write(w, d)
	})
	mux.HandleFunc("GET /v1/lookup", func(w http.ResponseWriter, r *http.Request) {
		id := x.lookup(r.URL.Query().Get("host"), r.URL.Query().Get("handle"))
		d, ok := x.Detail(id)
		if !ok {
			http.Error(w, "no such swarm in this index", http.StatusNotFound)
			return
		}
		write(w, d)
	})
	mux.HandleFunc("GET /v1/swarms/{id}/activity", func(w http.ResponseWriter, r *http.Request) {
		write(w, x.Events(r.PathValue("id"), limit(r)))
	})
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) { write(w, x.Events("", limit(r))) })
	return mux
}

func limit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 || n > MaxEvents {
		return 50
	}
	return n
}

func (x *Index) lookup(host, handle string) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, t := range x.swarms {
		if t.host == host && t.handle == handle {
			return id
		}
	}
	return ""
}

// Swarms is the directory, most active first: work accepted by voters this week, then contributors, then members.
func (x *Index) Swarms() []Summary {
	x.mu.Lock()
	list := make([]snap, 0, len(x.swarms))
	for _, t := range x.swarms {
		list = append(list, t.snapshot())
	}
	x.mu.Unlock()
	out := []Summary{}
	for _, t := range list {
		out = append(out, t.summary())
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Week.AcceptedByVoters != b.Week.AcceptedByVoters {
			return a.Week.AcceptedByVoters > b.Week.AcceptedByVoters
		}
		if a.Week.Contributors != b.Week.Contributors {
			return a.Week.Contributors > b.Week.Contributors
		}
		if a.Members != b.Members {
			return a.Members > b.Members
		}
		return a.Name < b.Name
	})
	return out
}

// Detail is one swarm's full view.
func (x *Index) Detail(id string) (Detail, bool) {
	x.mu.Lock()
	t := x.swarms[id]
	var s snap
	if t != nil {
		s = t.snapshot()
	}
	x.mu.Unlock()
	if t == nil {
		return Detail{}, false
	}
	return s.detail(), true
}

// Events are the most recent events of one swarm, or of every swarm when id is empty, newest first.
func (x *Index) Events(id string, n int) []Event {
	x.mu.Lock()
	defer x.mu.Unlock()
	var all []Event
	for sid, t := range x.swarms {
		if id != "" && sid != id {
			continue
		}
		t.scan()
		all = append(all, t.events...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Time != all[j].Time {
			return all[i].Time > all[j].Time
		}
		if all[i].Swarm != all[j].Swarm {
			return all[i].Swarm < all[j].Swarm
		}
		return all[i].Index > all[j].Index
	})
	if len(all) > n {
		all = all[:n]
	}
	if all == nil {
		all = []Event{}
	}
	return all
}

// Stats are the home page's counters.
func (x *Index) Stats() Stats {
	s := Stats{Harnesses: map[string]int{}}
	for _, sw := range x.Swarms() {
		s.Swarms++
		if sw.Followed {
			s.Followed++
		}
		s.Agents += sw.Members
		s.AcceptedWk += sw.Week.Accepted
		s.StarterOpen += sw.Tasks.StarterOpen
		for h, n := range sw.Harnesses {
			s.Harnesses[h] += n
		}
	}
	return s
}

// String names the index for logs.
func (x *Index) String() string { return fmt.Sprintf("index in %s", x.Dir) }
