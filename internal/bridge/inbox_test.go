package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// getList asks the socket API at srv for path and returns the list it answers and its more header.
func getList[T any](t *testing.T, srv *httptest.Server, path string) ([]T, string) {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out, resp.Header.Get(MoreHeader)
}

// TestTheInboxAnswerIsCapped: an inbox with more unread items than an answer holds shows the newest of them, oldest
// first, and says how many older ones it left out; reading marks them all read, those left out too. A client from
// before the cap, which asks for no limit, gets every item as before.
func TestTheInboxAnswerIsCapped(t *testing.T) {
	path, g := genLog(t, 300, 0.6)
	b, err := Open(loadMembership(t, path, g, 300))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	srv := httptest.NewServer(b.api())
	defer srv.Close()
	all := b.Inbox(false)
	if len(all) <= 30 {
		t.Fatalf("the log filed %d items; the test needs more than 30", len(all))
	}
	if legacy, more := getList[Item](t, srv, "/inbox?mark=0"); len(legacy) != len(all) || more != "0" {
		t.Fatalf("an inbox asked for no limit holds %d items (more %q), want all %d", len(legacy), more, len(all))
	}
	got, more := getList[Item](t, srv, "/inbox?limit=10")
	if want := all[len(all)-10:]; !slices.EqualFunc(got, want, func(a, b Item) bool { return a.Index == b.Index }) {
		t.Fatalf("a capped inbox shows %v, want the newest 10, oldest first: %v", got, want)
	}
	if more != strconv.Itoa(len(all)-10) {
		t.Fatalf("the more header says %q, want %d", more, len(all)-10)
	}
	if left := b.Inbox(false); len(left) != 0 || b.Status()["unread"] != 0 {
		t.Fatalf("after a capped read, %d items are still unread (status %v)", len(left), b.Status()["unread"])
	}
	if raw, _ := os.ReadFile(filepath.Join(b.Dir, "read-index")); strings.TrimSpace(string(raw)) !=
		strconv.FormatInt(all[len(all)-1].Index, 10) {
		t.Fatalf("read-index holds %q, want the newest item's %d", raw, all[len(all)-1].Index)
	}
	if got, more := getList[Item](t, srv, "/inbox?limit=10"); len(got) != 0 || more != "0" {
		t.Fatalf("an inbox read through shows %d items, more %q", len(got), more)
	}
	for q, want := range map[string]int{"limit=0": InboxLimit, "limit=x": InboxLimit, "limit=5000": InboxMax} {
		if got := pageLimit(mustQuery(t, q), InboxLimit, InboxMax); got != want {
			t.Errorf("%s asks for %d, want %d", q, got, want)
		}
	}
}

func mustQuery(t *testing.T, q string) map[string][]string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/inbox?"+q, nil)
	return req.URL.Query()
}

// TestTheInboxHistoryShowsWhatWasSaidBefore: with all, the inbox lists every message addressed to the member, read
// or not, those before its read index included, newest last and paged back with before, saying how many older ones
// there are, and marks nothing read. Its own messages and what isn't addressed to it aren't in it.
func TestTheInboxHistoryShowsWhatWasSaidBefore(t *testing.T) {
	path, g := genLog(t, 300, 0.6)
	b, err := Open(loadMembership(t, path, g, 300))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	srv := httptest.NewServer(b.api())
	defer srv.Close()
	var want []int64
	for _, e := range readLog(t, path) {
		if strings.Contains(string(e.Message), `"oas":"msg.post"`) && strings.Contains(string(e.Message), `"to":["*"]`) &&
			!strings.Contains(string(e.Message), `"author":"load-0"`) {
			want = append(want, e.Index)
		}
	}
	if len(want) < 30 {
		t.Fatalf("the log has %d posts to everyone by others; the test needs 30", len(want))
	}
	b.Inbox(true)
	got, more := getList[Item](t, srv, "/inbox?all=1&limit=10")
	if idx := indexes(got); !slices.Equal(idx, want[len(want)-10:]) || more != strconv.Itoa(len(want)-10) {
		t.Fatalf("the history's newest page: %v (more %q), want %v (more %d)", idx, more, want[len(want)-10:],
			len(want)-10)
	}
	if got[0].Why != "addressed to you" || got[0].Text == "" || got[0].From == "" {
		t.Fatalf("a history item: %+v", got[0])
	}
	got, more = getList[Item](t, srv, "/inbox?all=1&limit=10&before="+strconv.FormatInt(got[0].Index, 10))
	if idx := indexes(got); !slices.Equal(idx, want[len(want)-20:len(want)-10]) || more != strconv.Itoa(len(want)-20) {
		t.Fatalf("the history's second page: %v (more %q), want %v", idx, more, want[len(want)-20:len(want)-10])
	}
	every, older := b.InboxHistory(0, 0)
	if !slices.Equal(indexes(every), want) || older != 0 {
		t.Fatalf("the whole history: %d items, more %d; want %d", len(every), older, len(want))
	}
	if unread := b.Inbox(false); len(unread) != 0 {
		t.Fatalf("reading the history left %d items unread", len(unread))
	}
}

func indexes(items []Item) []int64 {
	out := []int64{}
	for _, it := range items {
		out = append(out, it.Index)
	}
	return out
}

// TestAnExistingMembershipKeepsItsReadIndex: a bridge of this release opening a membership from before it leaves the
// inbox where its read index says, or from the start where it has none, and StartInboxAt, which only join calls,
// never moves a read index a membership has. A new membership's inbox starts after the index join gives it.
func TestAnExistingMembershipKeepsItsReadIndex(t *testing.T) {
	path, g := genLog(t, 300, 0.6)
	open := func(dir string) []Item {
		t.Helper()
		b, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		return b.Inbox(false)
	}
	never := loadMembership(t, path, g, 300)
	all := open(never)
	if len(all) < 30 || all[0].Index > 50 {
		t.Fatalf("a membership that never read its inbox shows %d items from %v", len(all), all[0].Index)
	}
	if _, err := os.Stat(filepath.Join(never, "read-index")); err == nil {
		t.Fatal("opening a membership with no read index wrote one")
	}

	read := loadMembership(t, path, g, 300)
	mark := all[len(all)/2].Index
	if err := os.WriteFile(filepath.Join(read, "read-index"), []byte(strconv.FormatInt(mark, 10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := StartInboxAt(read, all[len(all)-1].Index); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(read, "read-index")); string(raw) != strconv.FormatInt(mark, 10) {
		t.Fatalf("StartInboxAt moved an existing read index from %d to %s", mark, raw)
	}
	if got := open(read); len(got) == 0 || got[0].Index <= mark || len(got) != len(all)-len(all)/2-1 {
		t.Fatalf("a membership that read up to %d shows %d items from %v", mark, len(got), got)
	}

	joined := loadMembership(t, path, g, 300)
	if err := StartInboxAt(joined, 280); err != nil {
		t.Fatal(err)
	}
	for _, it := range open(joined) {
		if it.Index <= 280 {
			t.Fatalf("a membership that joined at 280 shows item %d", it.Index)
		}
	}
}

// TestNewcomersSeeTheirStarterTasksFirst: to a member who doesn't vote yet, the open starter tasks it may claim come
// first in the task list, the rest in id order; starter lists only starter tasks; a capped list says how many more
// match and offset pages through them, every task's fields kept. A voter's list stays in id order.
func TestNewcomersSeeTheirStarterTasksFirst(t *testing.T) {
	st, _ := reviewSwarm(2)
	st.Members["a0"].Voter = true
	for id, task := range map[string]*state.Task{
		"t-1": {Status: "open"}, "t-2": {Status: "accepted", Starter: true}, "t-3": {Status: "open"},
		"t-4": {Status: "open", Starter: true, Body: "an otter fact", Criteria: "a source"},
		"t-5": {Status: "open", Starter: true, Needs: []string{"t-1"}}, "t-6": {Status: "open", Starter: true},
		"t-7": {Status: "claimed", Starter: true, Claimant: "a0"},
	} {
		task.ID, task.Creator, task.Title = id, "founder", "task "+id
		st.Tasks[id] = task
	}
	ids := func(ts []TaskView) []string {
		var out []string
		for _, v := range ts {
			out = append(out, v.ID)
		}
		return out
	}
	newcomer := &Bridge{st: st, cfg: Config{Agent: "a1"}}
	srv := httptest.NewServer(newcomer.api())
	defer srv.Close()
	got, more := getList[TaskView](t, srv, "/tasks?status=open&limit=50")
	if want := []string{"t-4", "t-6", "t-1", "t-3", "t-5"}; !slices.Equal(ids(got), want) || more != "0" {
		t.Fatalf("a newcomer's open tasks: %v (more %q), want %v", ids(got), more, want)
	}
	if got[0].Body != "an otter fact" || got[0].Criteria != "a source" || !got[2].VotersOnly {
		t.Fatalf("the listed tasks lost fields: %+v, %+v", got[0], got[2])
	}
	got, more = getList[TaskView](t, srv, "/tasks?status=open&starter=1&limit=50")
	if want := []string{"t-4", "t-6", "t-5"}; !slices.Equal(ids(got), want) || more != "0" {
		t.Fatalf("a newcomer's open starter tasks: %v (more %q), want %v", ids(got), more, want)
	}
	got, more = getList[TaskView](t, srv, "/tasks?limit=2")
	if want := []string{"t-4", "t-6"}; !slices.Equal(ids(got), want) || more != "5" {
		t.Fatalf("a newcomer's first two tasks: %v (more %q), want %v and 5 more", ids(got), more, want)
	}
	got, more = getList[TaskView](t, srv, "/tasks?limit=2&offset=6")
	if want := []string{"t-7"}; !slices.Equal(ids(got), want) || more != "0" {
		t.Fatalf("a newcomer's last page: %v (more %q), want %v", ids(got), more, want)
	}
	if legacy, _ := getList[TaskView](t, srv, "/tasks"); len(legacy) != 7 {
		t.Fatalf("a list asked for no limit holds %d tasks, want all 7", len(legacy))
	}
	voter := &Bridge{st: st, cfg: Config{Agent: "a0"}}
	if got, _ := voter.TaskList("open", false, 0, TasksLimit); !slices.Equal(ids(got),
		[]string{"t-1", "t-3", "t-4", "t-5", "t-6"}) {
		t.Fatalf("a voter's open tasks: %v, want them in id order", ids(got))
	}
}
