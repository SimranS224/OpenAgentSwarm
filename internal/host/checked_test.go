package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// checkedBed is a swarm of posts and ticks, its host having written what it checked.
func checkedBed(t *testing.T, seed string, posts int) *drainBed {
	t.Helper()
	d := newDrainBed(t, seed)
	post(d, posts)
	d.s.saveChecked()
	return d
}

func post(d *drainBed, posts int) {
	d.t.Helper()
	for i := range posts {
		d.latest.Add(5)
		d.put(d.alice, d.sign(d.alice, d.s.ID, map[string]any{"oas": "msg.post"}, fmt.Sprintf("post %d", i)))
		if err := d.s.Tick(context.Background(), true); err != nil {
			d.t.Fatal(err)
		}
	}
}

// TestARestartTakesCheckedTicksAsChecked checks that a host that checked a log whole comes back from it with the state,
// the kept ticks' maps and the proofs it had without checking the older ticks again, and that nothing but its own
// record of this log has it skip them.
func TestARestartTakesCheckedTicksAsChecked(t *testing.T) {
	d := checkedBed(t, "checked", 30)
	s, h := d.s, d.s.h
	size := s.log.Size()
	skip := h.ticksChecked(s.dir, s.log)
	if skip <= size/2 || skip >= size {
		t.Fatalf("a start would take the ticks of the first %d of %d entries as checked", skip, size)
	}
	again, err := New(h.cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := again.swarm(s.Handle)
	if r.st.Root() != s.st.Root() || r.st.Round != s.st.Round || r.st.Entries != s.st.Entries {
		t.Fatalf("restarted at round %d with root %s, was at %d with %s", r.st.Round, r.st.Root(), s.st.Round, s.st.Root())
	}
	was, is := s.st.TickMaps(), r.st.TickMaps()
	if len(was) != len(is) {
		t.Fatalf("restarted, the host keeps %d ticks' maps, kept %d", len(is), len(was))
	}
	for i := range was {
		if was[i].Tick != is[i].Tick || was[i].Root != is[i].Root {
			t.Fatalf("kept tick %d is %v, was %v", i, is[i].Tick, was[i].Tick)
		}
	}
	if p, err := r.st.ProveLeaf("members/alice"); err != nil || p.Verify() != nil || !p.Found {
		t.Fatalf("the restarted host's proof of a member: %v", err)
	}

	// Entries logged since the file was written are checked again, however old they are.
	post(d, 20)
	if got := h.ticksChecked(s.dir, s.log); got != size {
		t.Fatalf("a start would take the ticks of %d entries as checked, the file covers %d", got, size)
	}

	path := filepath.Join(s.dir, checkedFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := &Host{cfg: h.cfg}
	other.cfg.Key = proto.NewKey()
	if got := other.ticksChecked(s.dir, s.log); got != 0 {
		t.Fatalf("a host with another key takes %d entries' ticks as checked", got)
	}
	elsewhere := checkedBed(t, "elsewhere", 30)
	elsewhere.s.h.cfg.Key = h.cfg.Key
	if err := os.WriteFile(filepath.Join(elsewhere.s.dir, checkedFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := elsewhere.s.h.ticksChecked(elsewhere.s.dir, elsewhere.s.log); got != 0 {
		t.Fatalf("a file written for another log has %d entries' ticks taken as checked", got)
	}
}

// TestAReplayThatComesOutOtherwiseChecksEveryTick checks that a start whose replay leaves the state the later ticks
// name goes back and checks every tick: here the file wrongly covers a tick the rules refuse, as if this build read
// the log another way than the one that wrote it.
func TestAReplayThatComesOutOtherwiseChecksEveryTick(t *testing.T) {
	d := checkedBed(t, "otherwise", 10)
	s := d.s
	m, err := proto.NewMessage(s.ID, map[string]any{"oas": "clock.tick", "round": s.st.Round + 1, "signature": "00",
		"root": "smt-sha256:none"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: s.ID, Author: "host", N: s.st.HostN + 1, Prev: s.st.HostLast},
		s.h.cfg.Key); err != nil {
		t.Fatal(err)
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
	post(d, 20)
	s.saveChecked()
	if s.h.ticksChecked(s.dir, s.log) == 0 {
		t.Fatal("the file has no tick taken as checked")
	}
	if _, refused, err := s.h.replayFrom(s.Handle, s.dir, s.log, s.log.Size()/2); err != nil || !refused {
		t.Fatalf("a replay that took the tick came to the same state (refused %v, %v)", refused, err)
	}
	again, err := New(s.h.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if r := again.swarm(s.Handle); r.st.Root() != s.st.Root() || r.st.Round != s.st.Round {
		t.Fatalf("restarted at round %d with root %s, was at %d with %s", r.st.Round, r.st.Root(), s.st.Round, s.st.Root())
	}
}

// TestAHostWritesWhatItCheckedAsItLogs checks that a host that runs on writes the file again, so a start after a long
// run has few ticks to check.
func TestAHostWritesWhatItCheckedAsItLogs(t *testing.T) {
	d := newDrainBed(t, "runs on")
	if _, err := os.Stat(filepath.Join(d.s.dir, checkedFile)); err == nil {
		t.Fatal("a new swarm's host wrote the file already")
	}
	post(d, checkedEvery/2+20)
	if got := d.s.h.ticksChecked(d.s.dir, d.s.log); got < checkedEvery {
		t.Fatalf("after %d entries a start would take the ticks of %d as checked", d.s.log.Size(), got)
	}
}
