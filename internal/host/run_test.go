package host

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sumdbnote "golang.org/x/mod/sumdb/note"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

func ticks(d *drainBed) (n int) {
	kinds, _ := d.entries()
	for _, k := range kinds {
		if k == "clock.tick" {
			n++
		}
	}
	return n
}

// TestASwarmWhoseRelayHangsHoldsUpNoOther checks that a host goes on ticking its other swarms while one's relay takes a
// request and never answers, and that it works on the hung swarm once at a time meanwhile.
func TestASwarmWhoseRelayHangsHoldsUpNoOther(t *testing.T) {
	d := newDrainBed(t, "one hangs")
	h := d.s.h
	h.cfg.TickEvery = 50 * time.Millisecond
	var asked, inFlight, most atomic.Int64
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		most.Store(max(most.Load(), inFlight.Add(1)))
		defer inFlight.Add(-1)
		<-r.Context().Done()
	}))
	defer hung.Close()
	vkey, err := sumdbnote.NewEd25519VerifierKey("hung", ed25519.PrivateKey(proto.NewKey()).Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	beacon := *d.s.st.Policy.Beacon
	g := d.sign(&drainAuthor{id: "other", key: proto.NewKey()}, "", state.Genesis{Kind: "swarm.genesis", Name: "hung",
		Goal: "Its relay never answers", Join: state.Join{Mode: "open"}, HostKey: h.HostKey(), Rules: 4,
		Policy: state.Policy{Voting: "all", Relay: &state.Relay{Name: "hung", URL: hung.URL, VKey: vkey},
			Beacon: &beacon}}, "")
	if _, err := h.Create(g); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("never: " + what)
			}
		}
	}
	wait("the host asks the hung relay", func() bool { return inFlight.Load() > 0 })
	for i := range 3 {
		before := ticks(d)
		d.latest.Add(10)
		d.put(d.founder, d.sign(d.founder, d.s.ID, map[string]any{"oas": "msg.post"}, fmt.Sprintf("post %d", i)))
		wait("the other swarm ticks", func() bool { return ticks(d) > before })
	}
	if asked.Load() != 1 || inFlight.Load() != 1 {
		t.Fatalf("the hung relay was asked %d times and holds %d requests: the other swarm ticked only once it was let go",
			asked.Load(), inFlight.Load())
	}
	wait("the host gives the hung relay up", func() bool { return inFlight.Load() == 0 })
	if most.Load() != 1 {
		t.Fatalf("%d requests to the hung relay at once", most.Load())
	}
}

// TestAReplayStillChecksEveryTick checks that a restarted host rebuilds the state it had, and refuses a tick in its log
// whose signature isn't its round's, though the ticks are verified ahead of the replay.
func TestAReplayStillChecksEveryTick(t *testing.T) {
	d := newDrainBed(t, "replayed")
	s := d.s
	for i := range 40 {
		d.latest.Add(5)
		d.put(d.alice, d.sign(d.alice, s.ID, map[string]any{"oas": "msg.post"}, fmt.Sprintf("post %d", i)))
		if err := s.Tick(context.Background(), true); err != nil {
			t.Fatal(err)
		}
	}
	round, root := s.st.Round, s.st.Root()
	reopen := func() *Swarm {
		t.Helper()
		h, err := New(s.h.cfg)
		if err != nil {
			t.Fatal(err)
		}
		return h.swarm(s.Handle)
	}
	if r := reopen(); r.st.Round != round || r.st.Root() != root {
		t.Fatalf("restarted at round %d with root %s, was at %d with %s", r.st.Round, r.st.Root(), round, root)
	}

	sig := func(at uint64) string {
		b, err := s.h.drand.Round(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		return b.Signature
	}
	m, err := proto.NewMessage(s.ID, map[string]any{"oas": "clock.tick", "round": round + 1, "signature": sig(round + 2),
		"root": root}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: s.ID, Author: "host", N: s.st.HostN + 1, Prev: s.st.HostLast},
		s.h.cfg.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.Clone().Apply(s.log.Size(), mustID(t, m), m); err == nil ||
		!strings.Contains(err.Error(), "signature") {
		t.Fatalf("the rules take the tick, or refuse it for something else: %v", err)
	}
	_, canonical, err := proto.ID(m)
	if err != nil {
		t.Fatal(err)
	}
	leaf := tlog.LeafFor(canonical)
	if err := s.writeMsg(leaf, canonical); err != nil {
		t.Fatal(err)
	}
	if _, err := s.log.Append(leaf); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the first start finds a checked.json of the start before the tick was logged
		if r := reopen(); r.st.Round != round {
			t.Fatalf("restarted, the host took a tick at round %d with another round's signature", r.st.Round)
		}
		if _, err := os.Stat(filepath.Join(s.dir, checkedFile)); err == nil {
			t.Fatal("the host says the rules took every entry of a log whose last they refuse")
		}
	}

	if err := os.Remove(filepath.Join(s.dir, "msgs", fmt.Sprintf("%x", s.log.Leaf(7)))); err != nil {
		t.Fatal(err)
	}
	if _, err := New(s.h.cfg); err == nil || !strings.Contains(err.Error(), "entry 7") {
		t.Fatalf("a log whose entry 7 is gone opens: %v", err)
	}
}

// TestPublicPeersOnly checks that a host that reaches peers at public addresses only reads no relay and asks no witness
// a policy names on loopback, but does ask the witness its operator gave it there.
func TestPublicPeersOnly(t *testing.T) {
	d := newDrainBed(t, "public peers")
	s := d.s
	var asked atomic.Int64
	wit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer wit.Close()
	d.relay(d.sign(d.alice, s.ID, map[string]any{"oas": "msg.post"}, "relayed"))
	s.h.PublicPeers = true
	s.DrainRelay(context.Background())
	if _, at := d.entries("relayed"); at["relayed"] >= 0 {
		t.Fatal("the host read a relay on loopback")
	}
	target := witnessTarget{url: wit.URL}
	if _, err := s.askWitness(target, []byte("cp"), 1, 0); err == nil || !strings.Contains(err.Error(), "public address") ||
		asked.Load() != 0 {
		t.Fatalf("the host asked a policy's witness on loopback %d times: %v", asked.Load(), err)
	}
	s.h.cfg.WitnessURL = wit.URL
	if _, err := s.askWitness(target, []byte("cp"), 1, 0); err == nil || asked.Load() != 1 {
		t.Fatalf("the operator's own witness was asked %d times: %v", asked.Load(), err)
	}

	s.h.PublicPeers = false
	s.mu.Lock()
	s.relayDown = time.Time{}
	s.mu.Unlock()
	s.DrainRelay(context.Background())
	if _, at := d.entries("relayed"); at["relayed"] < 0 {
		t.Fatal("the host didn't read the relay once it may reach it anywhere")
	}
}
