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
