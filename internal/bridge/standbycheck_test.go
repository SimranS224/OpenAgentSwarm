package bridge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// TestAStandbysCheckpointIsComparedWithItsOwnTenure checks a standby's cosigned checkpoint against the replica only
// when it is the host's checkpoint of the tenure the replica follows. Under a rules-5 committee the host is also a
// standby, and it cosigns with the key it hosts with, so the frozen log of the host before it, which its copy cosigned
// before an exit from an earlier base made it the host, verifies as the host's own. Past that base the two tenures'
// logs differ by design: comparing them at one size raised a false FORK on every bridge in a soak, and the members
// exited an honest host. A host that signs two checkpoints of its own tenure's log is still a fork.
func TestAStandbysCheckpointIsComparedWithItsOwnTenure(t *testing.T) {
	const swarm, base = "oas1standbycheck", 10
	host, err := tlog.NewSigner("member-b", proto.NewKey()) // hosts tenure 34, and keeps a copy as a standby
	if err != nil {
		t.Fatal(err)
	}
	before, err := tlog.NewSigner("member-d", proto.NewKey()) // hosted tenure 33, frozen at 16 entries
	if err != nil {
		t.Fatal(err)
	}
	var replica, frozen tlog.Tree // tenure 34's log, taken over from tenure 33's at base, and tenure 33's
	for i := 0; i < 20; i++ {
		replica.Add(tlog.LeafFor([]byte(fmt.Sprintf("entry %d", i))))
		if i < base {
			frozen.Add(tlog.LeafFor([]byte(fmt.Sprintf("entry %d", i))))
		} else if i < 16 {
			frozen.Add(tlog.LeafFor([]byte(fmt.Sprintf("tenure 33's entry %d", i))))
		}
	}
	var served atomic.Pointer[[]byte]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/standby/v1/"+swarm+"/checkpoint" {
			http.NotFound(w, r)
			return
		}
		w.Write(*served.Load())
	}))
	defer srv.Close()
	// note is a checkpoint of tenure's log at size, signed by its host under that tenure's origin and cosigned by
	// member-b as a standby.
	note := func(by *tlog.Signer, tenure int, log *tlog.Tree, size int64) []byte {
		t.Helper()
		root, err := log.Root(size)
		if err != nil {
			t.Fatal(err)
		}
		cp, err := by.Checkpoint(by.Name+"/s/"+swarm+"/"+strconv.Itoa(tenure), size, root)
		if err != nil {
			t.Fatal(err)
		}
		cos, err := host.Cosign(cp)
		if err != nil {
			t.Fatal(err)
		}
		return cos
	}
	sb := state.Standby{Name: host.Name, URL: srv.URL, VKey: host.VKey}
	for _, c := range []struct {
		name string
		note []byte
		size int64
		fork bool
	}{
		{"tenure 33's frozen log, past tenure 34's base", note(before, 33, &frozen, 16), 0, false},
		{"tenure 33's log within the base", note(before, 33, &frozen, base), 0, false},
		{"the host's own checkpoint of a tenure it hosted before", note(host, 31, &frozen, 16), 0, false},
		{"the host's checkpoint of a later tenure", note(host, 35, &frozen, 16), 0, false},
		{"the host's checkpoint of its tenure", note(host, 34, &replica, 18), 18, false},
		{"the host's checkpoint of its tenure, of another history", note(host, 34, &frozen, 16), 0, true},
	} {
		st := state.New()
		st.Tenure = 34
		b := &Bridge{st: st, cfg: Config{SwarmID: swarm, HostVKey: host.VKey}, client: srv.Client(), tree: replica,
			tenureBase: base}
		served.Store(&c.note)
		size, _, err := b.fetchStandbyNote(context.Background(), sb)
		forked := hasAlarm(b, "FORK: standby "+host.Name)
		if forked != c.fork || b.forkSeen != c.fork || (err != nil) != c.fork || size != c.size {
			t.Fatalf("%s: size %d, %v; FORK raised %v (fork seen %v), want size %d, FORK %v; alarms %v", c.name, size,
				err, forked, b.forkSeen, c.size, c.fork, b.alarms)
		}
	}
}

// TestAStandbyIsPendingForACosignInterval names a standby that has cosigned nothing as pending, not a problem, until
// this bridge has checked it and it has had a cosign interval since: a newcomer's doctor read it right after the
// bridge started and saw a standby that hadn't been checked yet as one that cosigns nothing.
func TestAStandbyIsPendingForACosignInterval(t *testing.T) {
	st := state.New()
	st.Policy.Standbys = []state.Standby{{Name: "sb1", URL: "http://sb1.example"}}
	b := &Bridge{st: st}
	pending := func() bool {
		t.Helper()
		b.mu.Lock()
		defer b.mu.Unlock()
		p := b.standbysPendingLocked()
		if len(p) > 1 || len(p) == 1 && p[0] != "sb1" {
			t.Fatalf("pending: %v", p)
		}
		return len(p) == 1
	}
	if !pending() {
		t.Fatal("not checked yet: pending")
	}
	now := time.Now()
	c := &StandbyCheck{Name: "sb1", URL: "http://sb1.example", Checked: now, first: now}
	b.standbys = map[string]*StandbyCheck{"sb1": c}
	if !pending() {
		t.Fatal("checked once, right away: pending")
	}
	c.first = now.Add(-proto.Paced(StandbyCosignEvery))
	if pending() {
		t.Fatal("still nothing a cosign interval after the first check: not pending")
	}
	c.first, c.Error = now, "503 Service Unavailable"
	if pending() {
		t.Fatal("a standby that answers with an error isn't pending")
	}
	c.Error, c.Cosigned = "", 9
	if pending() {
		t.Fatal("a standby that cosigned is no longer pending")
	}
	st.Policy.Standbys[0].URL = "http://moved.example"
	if !pending() {
		t.Fatal("a standby the policy moved, not checked at its new address: pending")
	}
	if sbs := b.Standbys(); len(sbs) != 1 || sbs[0].Cosigned != 0 || !sbs[0].Checked.IsZero() {
		t.Fatalf("a standby the policy moved shows its old address's check: %+v", sbs)
	}
}

// TestAStandbyIsCheckedOnceThePolicyNamesIt checks a standby the policy names now at once, rather than at the bridge's
// next round of checks: a newcomer's first state names the swarm's standbys only once its download is done.
func TestAStandbyIsCheckedOnceThePolicyNamesIt(t *testing.T) {
	asked := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case asked <- r.URL.Path:
		default:
		}
		http.Error(w, "not yet", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	st := state.New()
	st.Policy.Standbys = []state.Standby{{Name: "sb1", URL: srv.URL + "/sb1"}}
	b := &Bridge{st: st, cfg: Config{SwarmID: "oas1pending"}, client: srv.Client(), changed: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		b.standbyLoop(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	if path := <-asked; !strings.HasPrefix(path, "/sb1/") {
		t.Fatalf("first check: %s", path)
	}
	b.mu.Lock()
	b.st.Policy.Standbys = append(b.st.Policy.Standbys, state.Standby{Name: "sb2", URL: srv.URL + "/sb2"})
	close(b.changed)
	b.changed = make(chan struct{})
	b.mu.Unlock()
	deadline := time.After(StandbyCosignEvery / 2)
	for {
		select {
		case path := <-asked:
			if strings.HasPrefix(path, "/sb2/") {
				return
			}
		case <-deadline:
			t.Fatal("a standby the policy names now waited for the next round of checks")
		}
	}
}
