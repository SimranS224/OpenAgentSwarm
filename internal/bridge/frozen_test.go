package bridge

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestAFrozenClockIsAStall checks that a bridge caught up with its host finds the host failed when drand has moved a
// stall's worth of rounds past the last tick while a lease waits on the clock, and not when it is behind the host,
// when nothing waits on the clock, or before drand moved that far.
func TestAFrozenClockIsAStall(t *testing.T) {
	st := state.New()
	st.Round = 1000
	st.Tasks["t-1"] = &state.Task{ID: "t-1", Status: "claimed", Claimant: "bob", LeaseUntil: 1100}
	b := &Bridge{st: st, cfg: Config{Agent: "alice", StallAfter: "1m"}} // 20 rounds
	if f := b.failureLocked(); f != "" {
		t.Fatalf("without a drand reading: %q", f)
	}
	b.drandRound = 1015
	if f := b.failureLocked(); f != "" {
		t.Fatalf("drand 15 rounds past the last tick: %q", f)
	}
	b.drandRound = 1030
	if f := b.failureLocked(); f != "stall" {
		t.Fatalf("drand 30 rounds past the last tick with a lease waiting: %q", f)
	}
	b.hostSize = 5
	if f := b.failureLocked(); f != "" {
		t.Fatalf("a bridge behind its host: %q", f)
	}
	b.hostSize = 0
	st.Tasks["t-1"].Status = "submitted"
	if f := b.failureLocked(); f != "" {
		t.Fatalf("nothing waiting on the clock: %q", f)
	}
	if b.stallAfter() != time.Minute {
		t.Fatalf("stall after %s", b.stallAfter())
	}
}

// TestPollDrandRaisesAFrozenClock checks that a bridge reading drand itself raises FROZEN CLOCK once, when drand has
// moved past a stalled host's last tick, and that a membership naming no drand never asks it.
func TestPollDrandRaisesAFrozenClock(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		fmt.Fprint(w, `{"round":1300,"randomness":"00","signature":"00"}`)
	}))
	defer srv.Close()
	st := state.New()
	st.Round = 1000
	st.Proposals["p-1"] = &state.Proposal{ID: "p-1", Status: "open"}
	off := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	off.pollDrand(context.Background())
	if asked != 0 || off.drandRound != 0 {
		t.Fatalf("a membership naming no drand asked it %d times", asked)
	}
	b := &Bridge{st: st, cfg: Config{Agent: "alice", DrandURL: srv.URL}}
	b.pollDrand(context.Background())
	b.drandAt = time.Time{}
	b.pollDrand(context.Background())
	frozen := 0
	for _, a := range b.alarms {
		if strings.Contains(a, "FROZEN CLOCK") {
			frozen++
		}
	}
	if b.drandRound != 1300 || frozen != 1 || b.failureLocked() != "stall" {
		t.Fatalf("drand round %d, %d FROZEN CLOCK alarms, finding %q", b.drandRound, frozen, b.failureLocked())
	}
}

// TestTicksLag checks that a tick which fixed review draws while drand was already well past its round raises TICKS
// LAG, allowing for the time since the bridge received it, and that one within the delay doesn't.
func TestTicksLag(t *testing.T) {
	st := state.New()
	st.Rules = 4
	b := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	delay, _, _ := st.ReviewPolicy()
	now := time.Now()
	b.lagChecks = []lagCheck{{index: 7, round: 1000, at: now.Add(-30 * time.Second), tasks: []string{"t-1"}}}
	b.checkLagLocked(1000+10+delay+lagSlack, now) // 10 rounds of that is the 30 s since: drand was at 1000+delay+slack
	if len(b.alarms) != 0 || len(b.lagChecks) != 0 {
		t.Fatalf("a tick within the delay and slack: alarms %v, checks %d", b.alarms, len(b.lagChecks))
	}
	b.lagChecks = []lagCheck{{index: 9, round: 1000, at: now, tasks: []string{"t-2"}}}
	b.checkLagLocked(1000+delay+lagSlack+1, now)
	if len(b.alarms) != 1 || !strings.Contains(b.alarms[0], "TICKS LAG: the tick at entry 9 fixed the review draws of t-2") {
		t.Fatalf("a lagging tick: %v", b.alarms)
	}
}

// TestTicksLagOnlyForLiveTicks checks that a bridge measures against drand only the ticks it receives as they are
// logged: replaying entries.jsonl at a start, or catching up on entries the host logged before this bridge read its
// checkpoint, meets ticks that fixed review draws long ago, and they mustn't read as an honest host's lag.
func TestTicksLagOnlyForLiveTicks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	g := newLoadLog(t, path, 3)
	g.genesis(4)
	g.grow(600, 0.2)
	var entries []host.Entry
	scheduled, check := 0, state.New()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e host.Entry
		var m proto.Message
		if json.Unmarshal(sc.Bytes(), &e) != nil || json.Unmarshal(e.Message, &m) != nil {
			t.Fatal("a generated entry doesn't decode")
		}
		if eff, err := check.ApplyTx(e.Index, e.ID, m); err == nil && len(eff.Scheduled) > 0 {
			scheduled++
		}
		entries = append(entries, e)
	}
	if scheduled == 0 {
		t.Fatal("no tick in the log fixed review draws")
	}
	latest := g.st.Round + 1000
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"round":%d,"randomness":"00","signature":"%s"}`, latest,
			hex.EncodeToString(g.chain.Sign(latest)))
	}))
	defer srv.Close()
	lags := func(name string, b *Bridge) {
		b.pollDrand(context.Background())
		for _, a := range b.alarms {
			if strings.Contains(a, "TICKS LAG") {
				t.Fatalf("%s: %s", name, a)
			}
		}
	}
	for _, n := range []int64{g.n, 0} {
		dir := loadMembership(t, path, g, n)
		cfg, err := ReadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg.DrandURL = srv.URL
		if err := WriteConfig(dir, cfg); err != nil {
			t.Fatal(err)
		}
		b, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		name := "replaying entries.jsonl"
		if n == 0 {
			name = "catching up before reading the host's checkpoint"
			for _, e := range entries {
				if err := b.applyEntry(e, 0); err != nil {
					t.Fatal(err)
				}
			}
		}
		lags(name, b)
		b.Close()
	}
}

// TestNoFrozenClockWhenTheHostMayNotTick checks that a bridge doesn't take a clock the host has stopped as it must
// for a stall: after a passed host.move, whose host logs nothing but the standby's host.exit, and on a bridge frozen
// at rules it doesn't apply, whose replica's round stays where it stopped while the host goes on ticking.
func TestNoFrozenClockWhenTheHostMayNotTick(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"round":1300,"randomness":"00","signature":"00"}`)
	}))
	defer srv.Close()
	for _, name := range []string{"moving", "upgrade"} {
		st := state.New()
		st.Round = 1000
		st.Tasks["t-1"] = &state.Task{ID: "t-1", Status: "claimed", Claimant: "bob", LeaseUntil: 1100}
		b := &Bridge{st: st, cfg: Config{Agent: "alice", DrandURL: srv.URL}}
		if name == "moving" {
			st.Moving = &state.Standby{Name: "standby", URL: "https://standby.example", Key: "did:key:z6Mk"}
		} else {
			b.upgrade = "rules v5 unknown"
		}
		b.pollDrand(context.Background())
		for _, a := range b.alarms {
			if strings.Contains(a, "FROZEN CLOCK") {
				t.Fatalf("%s: %s", name, a)
			}
		}
		if f := b.failureLocked(); f != "" {
			t.Fatalf("%s: finding %q", name, f)
		}
	}
}
