package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// The property test replays random logs two ways with this package's rules and requires the same verdict, error,
// effect and state root after every entry:
//
//   - in place, as ApplyTx and Tentative apply entries, undoing a rejected one from the undo log and hashing with the
//     Root cache (change.go, root.go), and
//   - the slow way, applying each entry to a deep copy of the state (Clone) and keeping the copy only if the rules
//     accept it, with each root computed afresh from the state's JSON.
//
// Both run the same rules, so a rules change is written once; what the comparison checks is that applying in place,
// undoing and caching give exactly what copying gives. In place, each log replays four ways: with ApplyTx; with
// Tentative and Undo before each ApplyTx, as the host does when it can't write an entry, checking the state is back as
// it was (no generated entry the rules refuse changes anything before it fails, so this is what exercises the undo of
// every kind of change); from JSON copies swapped in at random entries; and with Apply alone, as the host loads its
// own log, against Apply on a copy. Each replay builds new maps, and Go randomizes map iteration on every range.
// Every cached root is checked against one computed from the state's JSON. TestPropertyGolden pins what the rules do
// with the same logs.
//
// OAS_PROPERTY_LOGS sets how many logs (default 300, or 40 with -short, 6 with the race detector), OAS_PROPERTY_FIRST
// the first log's seed (default 1), and OAS_PROPERTY_ENTRIES their length (default 250, doubled for the rules-3 logs
// that mostly work tasks through).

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

// replayCopies is the slow path: each entry is applied to a deep copy of the state. With tx it keeps the copy only if
// the rules accept the entry, as ApplyTx does (a rejected entry still advances the entry count, but for newer rules,
// where nothing changes); without, it keeps it whatever happens, as Apply alone does.
func replayCopies(log []genEntry, tx bool) []step {
	st := New()
	out := make([]step, len(log))
	for i, e := range log {
		c := st.Clone()
		eff, err := c.Apply(int64(i), e.id, e.m)
		switch {
		case !tx || err == nil:
			st = c
		case !errors.Is(err, ErrNewerRules):
			st.Entries = int64(i) + 1
		}
		out[i] = step{err: errText(err), eff: eff, root: freshRoot(st)}
	}
	return out
}

// replayMode says how replayInPlace replays a log.
type replayMode int

const (
	viaTx     replayMode = iota // ApplyTx, as bridges and the host do
	viaApply                    // Apply without the transaction, as the host loads its own log
	viaClones                   // ApplyTx, swapping in a JSON copy of the state at random entries
	viaUndo                     // Tentative and Undo first, as the host does when a write fails, then ApplyTx
)

// replayInPlace replays a log on one state, and says what went wrong first, if anything: a cached root that differs
// from the state's JSON, or (viaUndo) an Undo that didn't put the state back as it was.
func replayInPlace(log []genEntry, mode replayMode, seed uint64) ([]step, string) {
	st := New()
	out := make([]step, len(log))
	problem := ""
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
		if mode == viaUndo {
			before := freshRoot(st)
			if _, err := st.Tentative(int64(i), e.id, e.m); err == nil {
				st.Undo()
				if problem == "" && (freshRoot(st) != before || st.Root() != before) {
					problem = fmt.Sprintf("entry %d (%s): Undo didn't put the state back", i, kindOf(e))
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
		if problem == "" && out[i].root != freshRoot(st) {
			problem = fmt.Sprintf("entry %d (%s): Root's cache differs from the state's JSON", i, kindOf(e))
		}
	}
	return out, problem
}

func kindOf(e genEntry) string {
	a, _ := e.m.Action()
	return a.Kind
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

func TestPropertyInPlaceMatchesCopies(t *testing.T) {
	logs, entries := envInt("OAS_PROPERTY_LOGS", 300), envInt("OAS_PROPERTY_ENTRIES", 250)
	first := uint64(envInt("OAS_PROPERTY_FIRST", 1))
	switch {
	case raceEnabled && os.Getenv("OAS_PROPERTY_LOGS") == "":
		logs = 3 // the state machine is single-threaded: CI runs the full count without -race, in its own step
	case testing.Short():
		logs = 40
	}
	var next, done, total, rejected, newer atomic.Int64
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
				seed := first - 1 + uint64(next.Add(1))
				if seed >= first+uint64(logs) {
					return
				}
				g := randomLog(seed, entries)
				copies := replayCopies(g.log, true)
				for _, c := range []struct {
					mode replayMode
					want []step
				}{{viaTx, copies}, {viaUndo, copies}, {viaClones, copies}, {viaApply, replayCopies(g.log, false)}} {
					got, problem := replayInPlace(g.log, c.mode, seed)
					if i, diff := compareSteps(c.want, got); i >= 0 {
						fail(fmt.Sprintf("seed %d, mode %d, entry %d (%s), in place vs copies:\n%s", seed, c.mode, i,
							kindOf(g.log[i]), diff))
					}
					if problem != "" {
						fail(fmt.Sprintf("seed %d, mode %d, %s", seed, c.mode, problem))
					}
				}
				if got, want := g.st.Root(), freshRoot(g.st); got != want {
					fail(fmt.Sprintf("seed %d: the generator's replica says root %s, its JSON gives %s", seed, got, want))
				}
				for _, s := range copies {
					if s.err != "" {
						rejected.Add(1)
					}
					if strings.Contains(s.err, ErrNewerRules.Error()) {
						newer.Add(1)
					}
				}
				total.Add(int64(len(copies)))
				done.Add(1)
			}
		}()
	}
	wg.Wait()
	for _, f := range failures {
		t.Error(f)
	}
	t.Logf("seeds %d to %d: %d logs, %d entries, %d rejected (%d past a move to newer rules), each replayed in place "+
		"4 ways against copies", first, first+uint64(logs)-1, done.Load(), total.Load(), rejected.Load(), newer.Load())
}

// goldenRoots is the digest of every verdict and root of the first 100 random logs of 200 entries, replayed by a
// build that applies rules up to 3. It pins what the rules do, which the property test can't, since both its sides
// run the same rules: a change that keeps the rules of existing versions must leave it alone. It pins the generator
// too. Re-record it only when the generator changes, and from the commit before that change: run TestPropertyGolden
// there with the new gen_test.go, and take the digest its failure prints.
//
// One of those logs (seed 12) votes itself onto rules 4 at entry 177. A build on rules up to 3 refuses everything after
// it as newer rules, which is what this digest recorded, so the test replays as such a build (capRules). goldenRoots4
// pins the same logs replayed by this build, which reads that log's last entries under rules 4.
const goldenRoots = "dc42789b859fb3a31c756e39eee7af19ed6f0cc53fd994ff6e895fb006d09bcd"

// goldenRoots4 is goldenRoots's logs replayed by this build, which applies rules 4.
const goldenRoots4 = "e6cf65d9c4b13570db6b933b88b8ca8fad710dc9d820f881d760449b54b8677a"

// capRules makes Apply refuse rules newer than v, as a build on older rules does, until the returned func runs.
func capRules(v int) func() {
	was := appliedRules
	appliedRules = v
	return func() { appliedRules = was }
}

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
	if testing.Short() || raceEnabled {
		t.Skip("replays 100 logs twice; the race detector makes that minutes")
	}
	for _, c := range []struct {
		cap    int
		golden string
	}{{3, goldenRoots}, {RulesVersion, goldenRoots4}} {
		restore := capRules(c.cap)
		copies := goldenDigest(func(l []genEntry) []step { return replayCopies(l, true) })
		inPlace := goldenDigest(func(l []genEntry) []step {
			s, _ := replayInPlace(l, viaTx, 0)
			return s
		})
		restore()
		if copies != c.golden || inPlace != c.golden {
			t.Errorf("golden digest, rules up to %d: recorded %s, copies %s, in place %s", c.cap, c.golden, copies,
				inPlace)
		}
	}
}

// TestRollbackRestoresEverything changes and adds one of each kind of object under an undo log, as an entry the rules
// reject partway would, and checks the rollback leaves the state and its root as they were.
func TestRollbackRestoresEverything(t *testing.T) {
	seeds := uint64(30)
	if raceEnabled {
		seeds = 6
	}
	for seed := uint64(1); seed <= seeds; seed++ {
		g := randomLog(seed, 200)
		st := g.st
		before, _ := proto.Canonical(st)
		root := st.Root()
		st.begin()
		st.Messages++
		st.AcceptedLog = append(st.AcceptedLog, AcceptRecord{Round: 1, By: "x"})
		for _, id := range sortedKeys(st.Members)[:1] {
			m := st.Members[id]
			st.touchMember(m)
			m.N, m.Credits, m.Roles = 99, append(m.Credits, Credit{Task: "t-x"}), nil
		}
		for _, id := range sortedKeys(st.Tasks) {
			tk := st.Tasks[id]
			st.touchTask(tk)
			tk.Status, tk.Submission = "gone", nil
		}
		for _, id := range sortedKeys(st.Proposals) {
			p := st.Proposals[id]
			st.touchProposal(p)
			p.Votes["x"], p.Electorate = "yes", nil
			for v := range p.Votes {
				delete(p.Votes, v)
				break
			}
		}
		for _, id := range sortedKeys(st.Repos) {
			r := st.Repos[id]
			st.touchRepo(r)
			r.Steps, r.Head = append(r.Steps[:0], RepoStep{Task: "t-x"}), "x"
		}
		st.insertMember(&Member{ID: "new-member", Key: "did:key:znew"})
		st.insertKey("did:key:znew", "new-member")
		st.insertTask(&Task{ID: "t-new"})
		st.insertProposal(&Proposal{ID: "p-new", Votes: map[string]string{}})
		st.insertRepo(&Repo{Name: "new-repo"})
		if st.Root() == root {
			t.Fatal("the changes didn't change the root")
		}
		st.rollback()
		after, _ := proto.Canonical(st)
		if string(after) != string(before) || st.Root() != root || freshRoot(st) != root {
			i := 0
			for i < len(after) && i < len(before) && after[i] == before[i] {
				i++
			}
			t.Fatalf("seed %d: the rollback didn't restore the state at byte %d:\n%s\n%s", seed, i,
				before[i:], after[i:])
		}
	}
}

// TestCanonicalStrings checks the root's string encoder against proto.Canonical's on awkward strings.
func TestCanonicalStrings(t *testing.T) {
	cases := []string{"", "plain", "\"\\/\b\f\n\r\t", "\x00\x01\x1f\x7f", "<>&", "é✓𝄞", "  ", "\xff", "a\xc3",
		"\xed\xa0\x80", "\xf0\x9f\x98", "ok\xe2\x82"}
	for i := 0; i < 2000; i++ {
		b := make([]byte, i%17)
		for j := range b {
			b[j] = byte((i*131 + j*29) % 256)
		}
		cases = append(cases, string(b))
	}
	for _, c := range cases {
		want, err := proto.Canonical(c)
		if err != nil {
			t.Fatal(err)
		}
		if got := appendString(nil, c); string(got) != string(want) {
			t.Fatalf("%q: got %s, want %s", c, got, want)
		}
	}
	for _, v := range []uint64{0, 1, 1<<53 - 1, 1 << 53, 1<<53 + 1, 1 << 60, 1<<64 - 1} {
		want, _ := proto.Canonical(v)
		if got := appendUint(nil, v); string(got) != string(want) {
			t.Fatalf("%d: got %s, want %s", v, got, want)
		}
	}
}

// TestRootOfHandMadeStates checks the root of states Apply never made: non-ASCII map keys, nil maps, rounds past
// 2^53.
func TestRootOfHandMadeStates(t *testing.T) {
	st := New()
	st.Members["é"] = &Member{ID: "é"}
	st.Members["z"] = &Member{ID: "z", Profile: Profile{Description: "a\xc3"}}
	st.AcceptedLog = []AcceptRecord{{Round: 1<<64 - 1, By: "<b>"}}
	if st.Root() != freshRoot(st) {
		t.Fatal("non-ASCII keys")
	}
	var empty State
	if empty.Root() != freshRoot(&empty) {
		t.Fatal("nil maps")
	}
}
