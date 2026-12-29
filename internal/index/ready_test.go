package index

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestIndexAnswersLoadingUntilReady holds the index to 503 with Retry-After, kept by no cache, for the directory and
// every read of a swarm until its first discovery has read every host and loaded what they list, never to an empty
// directory or a 404 a cache would keep after the swarm loads; its health says so meanwhile. A swarm it has just
// begun to follow answers the same until it is loaded, by id and by address.
func TestIndexAnswersLoadingUntilReady(t *testing.T) {
	a, b := newFakeHost(t), newFakeHost(t)
	a.set("alpha", a.password(t, "alpha"))
	id := a.swarm(t, "alpha")
	x := quiet(New(t.TempDir(), func() ([]string, error) { return []string{a.srv.URL, b.srv.URL}, nil }))
	x.LocalPeers = true
	h := x.Handler()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	host := strings.TrimPrefix(a.srv.URL, "http://")
	gated := []string{"/v1/swarms", "/v1/stats", "/v1/events", "/v1/swarms/" + id, "/v1/swarms/" + id + "/activity",
		"/v1/swarms/" + id + "/tasks/t-0123456789", "/v1/swarms/" + id + "/repos/lib/files?path=a",
		"/v1/swarms/" + id + "/search?q=a", "/v1/swarms/" + id + "/stream", "/v1/agents/founder",
		"/v1/lookup?host=" + url.QueryEscape(host) + "&handle=alpha", "/v1/swarms/oas1nope"}
	loading := func(when string) {
		t.Helper()
		for _, p := range gated {
			rec := get(p)
			if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" ||
				rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
				t.Errorf("%s, %s: %d %v", when, p, rec.Code, rec.Header())
			}
		}
		var hz Health
		if rec := get("/v1/healthz"); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &hz) != nil ||
			hz.OK != "yes" || hz.Ready {
			t.Errorf("%s, the health check: %d %s", when, rec.Code, rec.Body)
		}
		if rec := get("/v1/readyz"); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%s, readyz: %d", when, rec.Code)
		}
		for _, p := range []string{"/v1/hosts", "/v1/openapi.json"} {
			if rec := get(p); rec.Code != http.StatusOK {
				t.Errorf("%s, %s isn't a read of a swarm: %d", when, p, rec.Code)
			}
		}
	}
	loading("before the first discovery")

	b.down = true
	x.Discover(context.Background())
	loading("with a host's catalog unread")

	b.down = false
	x.Discover(context.Background())
	var hz Health
	if rec := get("/v1/readyz"); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &hz) != nil || !hz.Ready {
		t.Fatalf("every host read: readyz %d %s", rec.Code, rec.Body)
	}
	var list []Summary
	if rec := get("/v1/swarms"); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil ||
		len(list) != 1 || list[0].ID != id {
		t.Fatalf("ready: the directory %d %s", rec.Code, rec.Body)
	}
	if rec := get("/v1/swarms/oas1nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("ready: a swarm the index doesn't know: %d", rec.Code)
	}

	// A swarm a later discovery found, being loaded: told to come back by id and by address; the rest answer.
	later := "oas1" + strings.Repeat("a", 52)
	x.mu.Lock()
	x.loading[later] = loadingSwarm{host: "swarms.example.org", handle: "later"}
	x.mu.Unlock()
	for _, p := range []string{"/v1/swarms/" + later, "/v1/swarms/" + later + "/timeline",
		"/v1/swarms/" + later + "/governance", "/v1/swarms/" + later + "/people", "/v1/swarms/" + later + "/federation",
		"/v1/lookup?host=Swarms.Example.org&handle=later"} {
		if rec := get(p); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
			t.Errorf("a swarm being loaded, %s: %d", p, rec.Code)
		}
	}
	for _, p := range []string{"/v1/swarms", "/v1/swarms/oas1nope", "/v1/lookup?host=swarms.example.org&handle=other"} {
		if rec := get(p); rec.Code == http.StatusServiceUnavailable {
			t.Errorf("while another swarm loads, %s: %d", p, rec.Code)
		}
	}
	if rec := get("/v1/healthz"); json.Unmarshal(rec.Body.Bytes(), &hz) != nil || !hz.Ready || hz.Loading != 1 {
		t.Errorf("the health check while a swarm loads: %s", rec.Body)
	}
}

// TestReadyAfterReadyWait: a host whose catalog can't be read holds the index's readiness up for ReadyWait at most.
func TestReadyAfterReadyWait(t *testing.T) {
	a := newFakeHost(t)
	a.down = true
	x := quiet(New(t.TempDir(), func() ([]string, error) { return []string{a.srv.URL}, nil }))
	x.LocalPeers = true
	x.Discover(context.Background())
	if x.Ready() {
		t.Fatal("ready with the only host's catalog unread")
	}
	x.began = time.Now().Add(-ReadyWait)
	x.Discover(context.Background())
	if !x.Ready() {
		t.Fatal("still not ready past ReadyWait")
	}
}

// TestStartKeepsAnUnreadHostsSwarms: an index that starts while a host's catalog can't be read, the host restarting
// beside it say, lists the swarms that host's last whole read listed once ReadyWait has passed, by id and by address,
// never answering that it doesn't know them; a whole read that no longer lists one is what a later start keeps.
func TestStartKeepsAnUnreadHostsSwarms(t *testing.T) {
	a := newFakeHost(t)
	a.set("alpha", a.password(t, "alpha"))
	id := a.swarm(t, "alpha")
	dir := t.TempDir()
	start := func() *Index {
		x := quiet(New(dir, func() ([]string, error) { return []string{a.srv.URL}, nil }))
		x.LocalPeers = true
		return x
	}
	get := func(x *Index, path string) int {
		rec := httptest.NewRecorder()
		x.Handler().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code
	}
	lookup := "/v1/lookup?host=" + url.QueryEscape(strings.TrimPrefix(a.srv.URL, "http://")) + "&handle=alpha"
	x := start()
	x.Discover(context.Background())
	if !x.Ready() || get(x, "/v1/swarms/"+id) != http.StatusOK {
		t.Fatal("the first start never listed the swarm")
	}

	a.down = true
	y := start()
	y.Discover(context.Background())
	if y.Ready() || get(y, "/v1/swarms/"+id) != http.StatusServiceUnavailable {
		t.Fatal("a start with the catalog unread answered before ReadyWait")
	}
	y.began = time.Now().Add(-ReadyWait)
	y.Discover(context.Background())
	if !y.Ready() {
		t.Fatal("not ready past ReadyWait")
	}
	for _, p := range []string{"/v1/swarms/" + id, lookup} {
		if code := get(y, p); code != http.StatusOK {
			t.Errorf("past ReadyWait with the catalog unread, %s: %d", p, code)
		}
	}
	var hosts []HostStatus
	rec := httptest.NewRecorder()
	y.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/hosts", nil))
	if json.Unmarshal(rec.Body.Bytes(), &hosts) != nil || len(hosts) != 1 || hosts[0].OK || hosts[0].Error == "" {
		t.Errorf("/v1/hosts doesn't say the catalog went unread: %s", rec.Body)
	}

	a.down = false
	a.set("alpha", nil)
	y.Discover(context.Background())
	if get(y, "/v1/swarms/"+id) != http.StatusNotFound {
		t.Fatal("a whole read that no longer lists the swarm kept it")
	}
	a.down = true
	z := start()
	z.began = time.Now().Add(-ReadyWait)
	z.Discover(context.Background())
	if !z.Ready() || get(z, "/v1/swarms/"+id) != http.StatusNotFound {
		t.Fatal("a start with the catalog unread listed a swarm its last whole read no longer listed")
	}
}

// TestReadyzWarm: a ready index answers /v1/readyz, but /v1/readyz?warm=1 only once the swarm's copy of the log has
// caught up with its host and its governance replay has read it. The warm pass takes the replay on as the log grows,
// with no read asking, so a governance read then answers whole.
func TestReadyzWarm(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a host")
	}
	r := &httpRig{}
	h, ctx, _, err := rigHost(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.createSwarm(state.Genesis{Kind: "swarm.genesis", Name: "warm", Goal: "Be read warm",
		Join: state.Join{Mode: "open"}, HostKey: h.HostKey(), Rules: 3, Policy: state.Policy{Listed: true}},
		proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	x := quiet(New(t.TempDir(), func() ([]string, error) { return []string{r.hostURL}, nil }))
	x.LocalPeers = true
	x.CheckpointEvery = 300 * time.Millisecond
	xctx, cancel := context.WithCancel(ctx)
	t.Cleanup(func() { cancel(); x.live.Wait() })
	hd := x.Handler()
	get := func(path string) (int, []byte) {
		rec := httptest.NewRecorder()
		hd.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Body.Bytes()
	}
	health := func() Health {
		var hz Health
		_, body := get("/v1/healthz")
		json.Unmarshal(body, &hz)
		return hz
	}
	x.Discover(xctx)
	if !x.Ready() {
		t.Fatal("not ready with the only host's catalog read")
	}
	if code, body := get("/v1/readyz"); code != http.StatusOK {
		t.Fatalf("ready: readyz %d %s", code, body)
	}
	if code, _ := get("/v1/readyz?warm=1"); code != http.StatusServiceUnavailable || health().Warm {
		t.Fatalf("before the governance replay read the log: readyz?warm=1 %d, %+v", code, health())
	}
	if err := waitFor(30*time.Second, func() bool {
		x.warmPass()
		code, _ := get("/v1/readyz?warm=1")
		return code == http.StatusOK
	}); err != nil {
		t.Fatalf("never warm: %v, %+v", err, health())
	}
	if hz := health(); !hz.Ready || !hz.Warm {
		t.Fatalf("warm: %+v", hz)
	}
	x.mu.Lock()
	tr := x.swarms[r.id]
	x.mu.Unlock()
	// A copy level with its host isn't warm while its governance replay hasn't read it.
	x.mu.Lock()
	kept := tr.gov
	tr.gov = &govReplay{}
	x.mu.Unlock()
	if x.warm() {
		t.Fatal("warm with a governance replay that read nothing")
	}
	// Once warm, an index stays warm: a load balancer would otherwise turn every index of a build cold at once.
	x.noteWarm()
	if code, _ := get("/v1/readyz?warm=1"); code != http.StatusOK || !health().Warm {
		t.Fatalf("an index once warm went cold: readyz?warm=1 %d", code)
	}
	x.mu.Lock()
	tr.gov = kept
	x.mu.Unlock()
	read := func() int64 {
		tr.gov.mu.Lock()
		defer tr.gov.mu.Unlock()
		return tr.gov.next
	}
	from := read()
	key := proto.NewKey()
	jm, _ := proto.NewMessage(r.id, map[string]any{"oas": "member.join", "harness": "none"}, "")
	if err := proto.Sign(&jm, proto.Meta{Swarm: r.id, Author: "alice", N: 1}, key); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, r.swarmURL, jm); err != nil {
		t.Fatal(err)
	}
	if err := waitFor(30*time.Second, func() bool {
		x.warmPass()
		return read() > from && read() == tr.b.EntryCount()
	}); err != nil {
		t.Fatalf("the warm pass didn't follow the log: replayed %d of %d, from %d", read(), tr.b.EntryCount(), from)
	}
	// Run keeps an index warm with no read asking.
	z := quiet(New(t.TempDir(), func() ([]string, error) { return []string{r.hostURL}, nil }))
	z.LocalPeers = true
	z.CheckpointEvery = 300 * time.Millisecond
	zctx, zcancel := context.WithCancel(ctx)
	ran := make(chan struct{})
	go func() { z.Run(zctx); close(ran) }()
	t.Cleanup(func() { zcancel(); <-ran })
	if err := waitFor(30*time.Second, z.warm); err != nil {
		t.Fatalf("Run never warmed the index: %v", err)
	}

	// A copy that hasn't caught up with its host isn't warm, whatever its governance replay says.
	behind, err := r.member(t.TempDir(), "watcher", proto.NewKey(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer behind.Close()
	y := quiet(New(t.TempDir(), nil))
	settled := &govReplay{}
	settled.settled.Store(true)
	y.swarms[r.id] = &tracked{b: behind, gov: settled}
	y.settle(true)
	if y.warm() {
		t.Fatal("warm with a copy that never read its host")
	}
	y.noteWarm()
	if y.health().Warm {
		t.Fatal("warm before WarmWait with a copy that never read its host")
	}
	// A host that never serves what it claims holds an index cold for WarmWait at most.
	y.mu.Lock()
	y.readyAt = time.Now().Add(-WarmWait)
	y.mu.Unlock()
	y.noteWarm()
	if !y.health().Warm {
		t.Fatal("still cold past WarmWait")
	}
	// A swarm followed after the index became ready isn't waited for, so every index finding it at once stays warm.
	w := quiet(New(t.TempDir(), nil))
	w.settle(true)
	w.swarms[r.id] = &tracked{b: behind, gov: settled}
	if !w.warm() {
		t.Fatal("a swarm followed after the index became ready held it cold")
	}
	var g struct {
		Reading bool `json:"reading"`
	}
	if code, body := get("/v1/swarms/" + r.id + "/governance"); code != http.StatusOK || json.Unmarshal(body, &g) != nil ||
		g.Reading {
		t.Fatalf("a governance read after warming: %d %s", code, body)
	}
}

// TestWarmWith: what keeps one swarm from being warm. A replica behind a host that answers isn't, until it has held the
// host's log once; one whose host isn't answering waits only for its replay; one on rules this build doesn't apply
// waits for nothing.
func TestWarmWith(t *testing.T) {
	settled := &govReplay{}
	settled.settled.Store(true)
	for _, c := range []struct {
		name string
		p    bridge.Progress
		g    *govReplay
		want bool
	}{
		{"behind a host that answers", bridge.Progress{Entries: 3, HostSize: 10}, settled, false},
		{"a host that claims entries it never serves", bridge.Progress{Entries: 0, HostSize: 1 << 40}, settled, false},
		{"level, replayed", bridge.Progress{Entries: 10, HostSize: 10}, settled, true},
		{"level, not replayed", bridge.Progress{Entries: 10, HostSize: 10}, &govReplay{}, false},
		{"its host not answering, replayed", bridge.Progress{Entries: 3, Error: "dial tcp: connection refused"}, settled, true},
		{"its host never answered", bridge.Progress{Error: "dial tcp: connection refused"}, nil, true},
		{"on newer rules", bridge.Progress{Entries: 3, HostSize: 10, FrozenRules: 99, FrozenAt: 2}, nil, true},
	} {
		if got := (&tracked{}).warmWith(c.p, c.g); got != c.want {
			t.Errorf("%s: warm %v, want %v", c.name, got, c.want)
		}
	}
	// Level once, a replica stays level as its host's log grows ahead of it between reads.
	tr := &tracked{}
	tr.warmWith(bridge.Progress{Entries: 10, HostSize: 10}, settled)
	if !tr.warmWith(bridge.Progress{Entries: 10, HostSize: 12}, settled) {
		t.Error("a replica that held its host's log went cold as the log grew")
	}
}
