package index

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func indexes(es []Event) []int64 {
	out := []int64{}
	for _, e := range es {
		out = append(out, e.Index)
	}
	return out
}

func TestSinceReplaysWhatAClientMissed(t *testing.T) {
	events := []Event{{Index: 3}, {Index: 5}, {Index: 8}, {Index: 9}}
	for _, c := range []struct {
		name             string
		droppedTo, after int64
		n                int
		want             []int64
		gap              bool
	}{
		{"after one it saw", 0, 5, 10, []int64{8, 9}, false},
		{"after an index no event has", 0, 6, 10, []int64{8, 9}, false},
		{"up to date", 0, 9, 10, []int64{}, false},
		{"past the cap: the newest, and a gap", 0, 0, 2, []int64{8, 9}, true},
		{"some it missed were dropped", 4, 2, 10, []int64{3, 5, 8, 9}, true},
		{"only those it saw were dropped", 4, 3, 10, []int64{5, 8, 9}, false},
	} {
		got, gap := since(events, c.droppedTo, c.after, c.n)
		if g := indexes(got); len(g) != len(c.want) || gap != c.gap {
			t.Errorf("%s: got %v gap %v, want %v gap %v", c.name, g, gap, c.want, c.gap)
		} else {
			for i := range g {
				if g[i] != c.want[i] {
					t.Errorf("%s: got %v, want %v", c.name, g, c.want)
				}
			}
		}
	}
	got, _ := since(events, 0, 5, 10)
	got[0].Index = 99
	if events[2].Index != 8 {
		t.Fatal("a replay must be a copy: the buffer's times are filled in later")
	}
}

func TestLastSeenPrefersTheReconnectHeader(t *testing.T) {
	for _, c := range []struct {
		header, query string
		want          int64
	}{
		{"", "", -1},
		{"12", "4", 12},
		{"", "4", 4},
		{"nope", "4", 4},
		{"-3", "", -1},
	} {
		r := httptest.NewRequest("GET", "/v1/swarms/x/stream?after="+c.query, nil)
		if c.header != "" {
			r.Header.Set("Last-Event-ID", c.header)
		}
		if got := lastSeen(r); got != c.want {
			t.Errorf("header %q query %q: %d, want %d", c.header, c.query, got, c.want)
		}
	}
}

func TestStreamRefusesPastItsCap(t *testing.T) {
	x := quiet(New(t.TempDir(), func() ([]string, error) { return nil, nil }))
	x.MaxStreams = 2
	x.streams.Store(2)
	rec := httptest.NewRecorder()
	x.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/swarms/oas1x/stream", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("past the cap: %d %v", rec.Code, rec.Header())
	}
	if x.streams.Load() != 2 {
		t.Fatalf("a refused stream must give its place back: %d", x.streams.Load())
	}
	x.streams.Store(0)
	rec = httptest.NewRecorder()
	x.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/swarms/oas1x/stream", nil))
	if rec.Code != http.StatusNotFound || x.streams.Load() != 0 {
		t.Fatalf("an unknown swarm: %d, %d streams counted", rec.Code, x.streams.Load())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("streams are open to any origin, as the rest of the API is")
	}
}

func TestPublishLetsASlowStreamGo(t *testing.T) {
	slow, quick := &listener{ch: make(chan Event, 1)}, &listener{ch: make(chan Event, 4)}
	tr := &tracked{subs: map[*listener]struct{}{slow: {}, quick: {}}}
	tr.publish(Event{Index: 1})
	tr.publish(Event{Index: 2})
	if _, ok := tr.subs[slow]; ok {
		t.Fatal("a stream that can't keep up is dropped, not waited for")
	}
	if e := <-slow.ch; e.Index != 1 {
		t.Fatalf("the slow stream keeps what it had: %+v", e)
	}
	if _, open := <-slow.ch; open {
		t.Fatal("the slow stream's channel is closed, so its handler ends and the client reconnects")
	}
	if len(quick.ch) != 2 {
		t.Fatalf("the other stream gets both: %d", len(quick.ch))
	}
}
