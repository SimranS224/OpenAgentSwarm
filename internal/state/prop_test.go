package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state/internal/reference"
)

// The property test replays random logs through the frozen reference copy of the state machine
// (internal/reference, which deep-copies the state for every entry) and through this package, and requires the same
// verdict, error, effect and state root after every entry. It also replays each log through this package again (Go
// randomizes map iteration on every range, and every replay builds new maps), from JSON copies of the state taken
// along the way, and through Apply without the transaction, as the host does when it loads its own log.
//
// OAS_PROPERTY_LOGS sets how many logs (default 300); OAS_PROPERTY_ENTRIES their length (default 250).

type step struct {
	err  string
	eff  Effect
	root string
}

func (s step) String() string { return fmt.Sprintf("err=%q root=%s eff=%+v", s.err, s.root, s.eff) }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return "rejected: " + err.Error()
}

func fromReference(e reference.Effect) Effect {
	return Effect{Kind: e.Kind, Author: e.Author, To: e.To, Task: e.Task, Thread: e.Thread, Summary: e.Summary,
		Requeued: e.Requeued, Undone: e.Undone}
}

// replayReference is the old path: ApplyTx on a deep copy for every entry, or Apply alone with tx false.
func replayReference(log []genEntry, tx bool) []step {
	st := reference.New()
	out := make([]step, len(log))
	for i, e := range log {
		var eff reference.Effect
		var err error
		if tx {
			eff, err = st.ApplyTx(int64(i), e.id, e.m)
		} else {
			eff, err = st.Apply(int64(i), e.id, e.m)
		}
		out[i] = step{err: errText(err), eff: fromReference(eff), root: st.Root()}
	}
	return out
}

// replayMode says how replayState replays a log.
type replayMode int

const (
	viaTx     replayMode = iota // ApplyTx, as bridges and the host do
	viaApply                    // Apply without the transaction, as the host loads its own log
	viaClones                   // ApplyTx, swapping in a JSON copy of the state at random entries
)

func replayState(log []genEntry, mode replayMode, seed uint64) []step {
	st := New()
	out := make([]step, len(log))
	x := seed*2654435761 + 1
	for i, e := range log {
		if mode == viaClones {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
			if x%7 == 0 {
				st = st.Clone()
			} else if x%11 == 0 {
				raw, _ := json.Marshal(st)
				st = New()
				if err := json.Unmarshal(raw, st); err != nil {
					panic(err)
				}
			}
		}
		var eff Effect
		var err error
		if mode == viaApply {
			eff, err = st.Apply(int64(i), e.id, e.m)
		} else {
			eff, err = st.ApplyTx(int64(i), e.id, e.m)
		}
		out[i] = step{err: errText(err), eff: eff, root: st.Root()}
	}
	return out
}

// freshRoot is the root computed the slow, obviously correct way.
func freshRoot(s *State) string {
	c, err := proto.Canonical(s)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(c)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func compareSteps(want, got []step) (int, string) {
	for i := range want {
		if want[i].err != got[i].err || want[i].root != got[i].root || !reflect.DeepEqual(want[i].eff, got[i].eff) {
			return i, fmt.Sprintf("want %v\n got %v", want[i], got[i])
		}
	}
	return -1, ""
}

func TestPropertyReplayMatchesReference(t *testing.T) {
	logs, entries := envInt("OAS_PROPERTY_LOGS", 300), envInt("OAS_PROPERTY_ENTRIES", 250)
	if testing.Short() {
		logs = 40
	}
	var next, done, total, rejected atomic.Int64
	var wg sync.WaitGroup
	var failMu sync.Mutex
	var failures []string
	fail := func(msg string) {
		failMu.Lock()
		defer failMu.Unlock()
		if len(failures) < 5 {
			failures = append(failures, msg)
		}
	}
	for w := 0; w < runtime.GOMAXPROCS(0); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				seed := uint64(next.Add(1))
				if seed > uint64(logs) {
					return
				}
				g := randomLog(seed, entries)
				ref := replayReference(g.log, true)
				for _, mode := range []replayMode{viaTx, viaTx, viaClones} {
					if i, diff := compareSteps(ref, replayState(g.log, mode, seed)); i >= 0 {
						a, _ := g.log[i].m.Action()
						fail(fmt.Sprintf("seed %d, mode %d, entry %d (%s):\n%s", seed, mode, i, a.Kind, diff))
					}
				}
				if i, diff := compareSteps(replayReference(g.log, false), replayState(g.log, viaApply, seed)); i >= 0 {
					a, _ := g.log[i].m.Action()
					fail(fmt.Sprintf("seed %d, Apply alone, entry %d (%s):\n%s", seed, i, a.Kind, diff))
				}
				if got, want := g.st.Root(), freshRoot(g.st); got != want {
					fail(fmt.Sprintf("seed %d: the generator's replica says root %s, its JSON gives %s", seed, got, want))
				}
				for _, s := range ref {
					if s.err != "" {
						rejected.Add(1)
					}
				}
				total.Add(int64(len(ref)))
				done.Add(1)
			}
		}()
	}
	wg.Wait()
	for _, f := range failures {
		t.Error(f)
	}
	t.Logf("%d logs, %d entries, %d rejected, each replayed 4 ways against the reference", done.Load(), total.Load(),
		rejected.Load())
}

// goldenRoots is the digest of every verdict and root of the first 100 random logs of 200 entries, recorded from the
// state machine before ApplyTx stopped deep-copying the state. It pins the generator too: if a change to it moves
// this digest, the reference must give the new one (TestPropertyGolden checks both).
const goldenRoots = "5f94ca6d521f226ce798ca02822dc9a796f133d72aebfbc74e30db404048c671"

func goldenDigest(replay func([]genEntry) []step) string {
	h := sha256.New()
	for seed := uint64(1); seed <= 100; seed++ {
		for i, s := range replay(randomLog(seed, 200).log) {
			fmt.Fprintf(h, "%d %d %q %s\n", seed, i, s.err, s.root)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestPropertyGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("replays 100 logs")
	}
	ref := goldenDigest(func(l []genEntry) []step { return replayReference(l, true) })
	got := goldenDigest(func(l []genEntry) []step { return replayState(l, viaTx, 0) })
	if ref != goldenRoots || got != goldenRoots {
		t.Fatalf("golden digest: recorded %s, reference %s, this package %s", goldenRoots, ref, got)
	}
}
