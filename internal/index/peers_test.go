package index

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

const refusedPeer = "isn't a public address"

// TestIndexReachesPeersAtPublicAddressesOnly checks the default, as oas index serve runs: a swarm's bridge reaches its
// host at a public address only, so one on loopback is never read and the bridge's log says why, while an index given
// LocalPeers reads it.
func TestIndexReachesPeersAtPublicAddressesOnly(t *testing.T) {
	r := &httpRig{}
	h, ctx, wg, err := rigHost(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.createSwarm(state.Genesis{Kind: "swarm.genesis", Name: "peers", Goal: "Be read", Join: state.Join{Mode: "open"},
		HostKey: h.HostKey(), Policy: state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000}, Rules: 2}, proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	start := func(local bool) *Index {
		x := New(t.TempDir(), func() ([]string, error) { return []string{r.hostURL}, nil })
		x.LocalPeers = local
		x.Refresh, x.CheckpointEvery, x.Log = 300*time.Millisecond, 300*time.Millisecond, log.New(io.Discard, "", 0)
		x.Clock = func() uint64 { return 0 }
		wg.Go(func() { x.Run(ctx) })
		return x
	}
	local, public := start(true), start(false)
	if err := waitFor(60*time.Second, func() bool { d, ok := local.Detail(r.id); return ok && d.Members == 1 }); err != nil {
		t.Fatalf("an index given LocalPeers never read the swarm: %v", err)
	}
	if err := waitFor(30*time.Second, func() bool {
		raw, _ := os.ReadFile(filepath.Join(public.Dir, "swarms", r.id, "bridge.log"))
		return strings.Contains(string(raw), refusedPeer)
	}); err != nil {
		t.Fatalf("the default index's bridge never said it refused a host on loopback: %v", err)
	}
	public.mu.Lock()
	tr := public.swarms[r.id]
	public.mu.Unlock()
	if tr == nil || tr.b == nil || tr.b.Progress().Entries != 0 {
		t.Fatalf("the default index read a swarm on loopback: %+v", tr)
	}
}

// TestRestartWithTheHostDownServesTheKeptCopy: an index started again while the host of a swarm it follows is down
// opens the swarm from the copy it kept, without the host, and serves it once ready, by id and by address.
func TestRestartWithTheHostDownServesTheKeptCopy(t *testing.T) {
	r := &httpRig{}
	h, ctx, _, err := rigHost(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.createSwarm(state.Genesis{Kind: "swarm.genesis", Name: "kept", Goal: "Be read", Join: state.Join{Mode: "open"},
		HostKey: h.HostKey(), Policy: state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000}, Rules: 2}, proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	start := func() *Index {
		x := New(dir, func() ([]string, error) { return []string{r.hostURL}, nil })
		x.LocalPeers = true
		x.Refresh, x.CheckpointEvery, x.Log = 300*time.Millisecond, 300*time.Millisecond, log.New(io.Discard, "", 0)
		x.Clock = func() uint64 { return 0 }
		return x
	}
	x := start()
	xctx, cancel := context.WithCancel(ctx)
	go x.Run(xctx)
	if err := waitFor(60*time.Second, func() bool { d, ok := x.Detail(r.id); return ok && d.Members == 1 }); err != nil {
		t.Fatalf("the first start never read the swarm: %v", err)
	}
	time.Sleep(time.Second) // a checkpoint of the copy
	cancel()
	x.live.Wait()

	r.srv.Close()
	y := start()
	y.began = time.Now().Add(-ReadyWait)
	yctx, ycancel := context.WithCancel(ctx)
	t.Cleanup(func() { ycancel(); y.live.Wait() })
	y.Discover(yctx)
	if !y.Ready() {
		t.Fatal("not ready past ReadyWait")
	}
	if d, ok := y.Detail(r.id); !ok || d.Members != 1 {
		t.Fatalf("with the host down, the kept copy isn't served: %+v %v", d, ok)
	}
	rec := httptest.NewRecorder()
	y.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/lookup?host="+url.QueryEscape(strings.TrimPrefix(r.hostURL,
		"http://"))+"&handle=kept", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("with the host down, its address: %d %s", rec.Code, rec.Body)
	}
	// A load balancer's check: warm once the kept copy's governance replay has read it, though its host is down.
	if err := waitFor(30*time.Second, func() bool {
		y.warmPass()
		rec := httptest.NewRecorder()
		y.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/readyz?warm=1", nil))
		return rec.Code == http.StatusOK
	}); err != nil {
		t.Fatalf("with the host down, never warm: %v", err)
	}
}
