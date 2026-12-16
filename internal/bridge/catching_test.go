package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// hold keeps the first host request a test picks waiting until the test lets it go, so the test can read the bridge
// while it waits.
type hold struct {
	reached, release chan struct{}
	held, let        sync.Once
}

func newHold() *hold { return &hold{reached: make(chan struct{}), release: make(chan struct{})} }

func (h *hold) wait() {
	h.held.Do(func() {
		close(h.reached)
		<-h.release
	})
}

func (h *hold) letGo() { h.let.Do(func() { close(h.release) }) }

// catchUpBehind runs b's catch-up while the test reads b; however the test ends, it lets every hold go and waits for
// the catch-up before the bridge closes.
func catchUpBehind(t *testing.T, b *Bridge, holds ...*hold) <-chan error {
	done, ended := make(chan error, 1), make(chan struct{})
	go func() {
		done <- b.catchUp(context.Background())
		close(ended)
	}()
	t.Cleanup(func() {
		for _, h := range holds {
			h.letGo()
		}
		<-ended
	})
	return done
}

func (h *hold) reachedBy(t *testing.T, what string) {
	t.Helper()
	select {
	case <-h.reached:
	case <-time.After(30 * time.Second):
		t.Fatalf("the bridge never asked for %s", what)
	}
}

// socketStatus is the status the bridge's socket serves.
func socketStatus(t *testing.T, b *Bridge) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	b.api().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/status", nil))
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("status: %v: %s", err, rec.Body.Bytes())
	}
	return st
}

// wantCatchingUp checks that a status read during a catch-up is in the phase given, says so in a message holding want,
// and shows nothing from the replica's state, which is still the log's beginning.
func wantCatchingUp(t *testing.T, st map[string]any, phase, want string) map[string]any {
	t.Helper()
	c, _ := st["catching_up"].(map[string]any)
	if c == nil || c["phase"] != phase || !strings.Contains(c["message"].(string), want) {
		t.Fatalf("catching up (%s, %q): %v", phase, want, st["catching_up"])
	}
	for _, k := range []string{"goal", "rules", "member", "members", "voters", "tasks", "root", "unread",
		"checkpoint", "standbys", "relay", "fast_start"} {
		if v, ok := st[k]; ok {
			t.Errorf("%s: shows %s = %v, read from a state that isn't the swarm's yet", phase, k, v)
		}
	}
	if st["name"] != "load" || st["agent"] != "newcomer" {
		t.Errorf("%s: the membership's own name and agent: %v, %v", phase, st["name"], st["agent"])
	}
	return c
}

// TestStatusWhileAFastStartDownloads reads a newcomer's status while its fast start downloads the log and fetches the
// snapshot: it says how far the bridge is, and nothing of the genesis state the replica holds until the snapshot.
// Once the state is the snapshot's, status is whole again, and once the background replay ends it says how it ended.
func TestStatusWhileAFastStartDownloads(t *testing.T) {
	r := newFastRig(t, 1500, nil)
	page, snap := newHold(), newHold()
	r.wrap = func(w http.ResponseWriter, req *http.Request, next http.Handler) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/entries") && req.URL.Query().Get("from") == "1001":
			page.wait()
		case strings.HasSuffix(req.URL.Path, "/snapshot"):
			snap.wait()
		}
		next.ServeHTTP(w, req)
	}
	b := r.bridge("newcomer", "on")
	wantCatchingUp(t, socketStatus(t, b), "start", "asking the host for the swarm's log")
	done := catchUpBehind(t, b, page, snap)
	page.reachedBy(t, "the log's second page")
	c := wantCatchingUp(t, socketStatus(t, b), "download", "downloading the swarm's log: 1001 of ")
	if of, _ := c["of"].(float64); int64(of) < r.g.n-1 || c["percent"] == nil {
		t.Fatalf("the download's progress: %v (the log holds %d)", c, r.g.n)
	}
	if b.Status()["goal"] == nil {
		t.Fatal("Status itself left out the state, which the index reads") // only the socket's view is reduced
	}
	page.letGo()
	snap.reachedBy(t, "the snapshot")
	wantCatchingUp(t, socketStatus(t, b), "snapshot", "fetching the witnessed snapshot of its state at entry ")
	snap.letGo()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	st := socketStatus(t, b)
	if st["catching_up"] != nil || st["goal"] == nil || st["fast_start"] == nil || st["history_verified"] != nil {
		t.Fatalf("after the fast start: catching_up %v, goal %v, fast_start %v, history_verified %v",
			st["catching_up"], st["goal"], st["fast_start"], st["history_verified"])
	}
	waitVerified(t, b)
	v, _ := socketStatus(t, b)["history_verified"].(map[string]any)
	if v == nil || v["held"] != true || !strings.HasPrefix(v["message"].(string), "history verified") {
		t.Fatalf("after the background replay: %v", v)
	}
}

// TestStatusWhileTheLogReplays reads a newcomer's status while it replays the log page by page, as a bridge without a
// fast start does: it says how far the replay is against the host's size.
func TestStatusWhileTheLogReplays(t *testing.T) {
	r := newFastRig(t, 1500, nil)
	page := newHold()
	r.wrap = func(w http.ResponseWriter, req *http.Request, next http.Handler) {
		if strings.HasSuffix(req.URL.Path, "/entries") && req.URL.Query().Get("from") == "1000" {
			page.wait()
		}
		next.ServeHTTP(w, req)
	}
	b := r.bridge("newcomer", "off")
	done := catchUpBehind(t, b, page)
	page.reachedBy(t, "the log's second page")
	c := wantCatchingUp(t, socketStatus(t, b), "replay", "replaying the swarm's log: 1000 of ")
	if of, _ := c["of"].(float64); int64(of) != r.g.n {
		t.Fatalf("the replay's progress: %v (the log holds %d)", c, r.g.n)
	}
	page.letGo()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := socketStatus(t, b); st["catching_up"] != nil || st["goal"] == nil {
		t.Fatalf("caught up: catching_up %v, goal %v", st["catching_up"], st["goal"])
	}
}
