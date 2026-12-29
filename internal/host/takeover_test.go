package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	sumdbnote "golang.org/x/mod/sumdb/note"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/drand"
	"github.com/earakely-scale/OpenAgentSwarm/internal/exitcert"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestATakeoverTicksUpToDrandBeforeItServes is the host's side of the validation soak's needless exit. The standby an
// exit moves a swarm to takes over the clock the host before left, and the rules have it tick first at each round no
// tick may pass, here a claim window's close, that clock passed while the swarm waited for the exit. It used to tick
// once a wake, at the earliest such round, and reach drand only at its next interval's tick, so for that while its
// newest tick lagged drand by the whole takeover, and members' bridges found its clock frozen and left it. It now ticks
// through every such round up to drand's latest before it serves the swarm.
func TestATakeoverTicksUpToDrandBeforeItServes(t *testing.T) {
	chain := beacon.NewSigner([]byte("takeover ticks up"))
	var latest atomic.Uint64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := latest.Load()
		if p := strings.TrimPrefix(r.URL.Path, "/public/"); p != "latest" {
			fmt.Sscan(p, &n)
		}
		fmt.Fprintf(w, `{"round":%d,"randomness":"00","signature":"%x"}`, n, chain.Sign(n))
	}))
	defer srv.Close()

	old, err := New(Config{Dir: t.TempDir(), Name: "old.example", URL: "http://old.example", Key: proto.NewKey(),
		AllowCreate: true, DisableTicks: true, DrandURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	sbKey := proto.NewKey()
	sbPub := ed25519.PrivateKey(sbKey).Public().(ed25519.PublicKey)
	vkey, err := sumdbnote.NewEd25519VerifierKey("standby-a", sbPub)
	if err != nil {
		t.Fatal(err)
	}
	sb := state.Standby{Name: "standby-a", URL: "http://standby.example", Key: proto.DIDKey(sbPub), VKey: vkey}
	type author struct {
		id   string
		key  []byte
		n    uint64
		last string
	}
	founder := &author{id: "founder", key: proto.NewKey()}
	alice := &author{id: "alice", key: proto.NewKey()}
	sign := func(a *author, swarm string, action any) proto.Message {
		t.Helper()
		m, err := proto.NewMessage(swarm, action, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Sign(&m, proto.Meta{Swarm: swarm, Author: a.id, N: a.n + 1, Prev: a.last}, a.key); err != nil {
			t.Fatal(err)
		}
		return m
	}
	g := sign(founder, "", state.Genesis{Kind: "swarm.genesis", Name: "takeover", Goal: "Take it over",
		Join: state.Join{Mode: "open"}, HostKey: old.HostKey(), Rules: 5,
		Policy: state.Policy{Voting: "all", Lease: 6000, Standbys: []state.Standby{sb},
			Beacon: &state.Beacon{ChainHash: strings.Repeat("0b", 32), PublicKey: chain.PublicKeyHex(), Period: 3,
				Scheme: beacon.Scheme}}})
	s, err := old.Create(g)
	if err != nil {
		t.Fatal(err)
	}
	founder.n, founder.last = 1, mustID(t, g)
	put := func(a *author, action map[string]any) {
		t.Helper()
		_, id, err := s.append(sign(a, s.ID, action))
		if err != nil {
			t.Fatalf("%s: %v", action["oas"], err)
		}
		a.n, a.last = a.n+1, id
	}
	put(alice, map[string]any{"oas": "member.join", "harness": "test"})
	put(founder, map[string]any{"oas": "task.create", "title": "work", "starter": true})
	put(alice, map[string]any{"oas": "task.claim", "task": state.ShortID("t-", founder.last)})
	if err := s.tickAt(drand.Beacon{Round: 1000, Signature: hex.EncodeToString(chain.Sign(1000))}); err != nil {
		t.Fatal(err)
	}
	closes, task := s.st.NextWindowRound()
	if task == "" || closes <= 1000 || closes > 1200 {
		t.Fatalf("the claim's window closes at round %d (%q), want soon after the tick at 1000", closes, task)
	}

	// The host stops; drand reaches 2000 by the time two of the two voters signed the exit to the standby.
	base := s.log.Size()
	root, err := s.log.Root(base)
	if err != nil {
		t.Fatal(err)
	}
	x := state.ExitStatement{Swarm: s.ID, Tenure: 1, BaseSize: base,
		BaseRoot: base64.StdEncoding.EncodeToString(root[:]), Target: sb}
	var sigs []proto.Message
	for _, a := range []*author{founder, alice} {
		sig, err := exitcert.Sign(x, a.id, a.key)
		if err != nil {
			t.Fatal(err)
		}
		sigs = append(sigs, sig)
	}
	exit, err := proto.NewMessage(s.ID, map[string]any{"oas": "host.exit", "swarm": x.Swarm, "tenure": x.Tenure,
		"base_size": x.BaseSize, "base_root": x.BaseRoot, "target": x.Target, "signatures": sigs}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&exit, proto.Meta{Swarm: s.ID, Author: sb.Name, N: 1}, sbKey); err != nil {
		t.Fatal(err)
	}
	latest.Store(2000)
	nh, err := New(Config{Dir: t.TempDir(), Name: "standby.example", URL: sb.URL, Key: sbKey, DrandURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	carried := iter.Seq2[Entry, error](func(yield func(Entry, error) bool) {
		for i := range base {
			if !yield(s.entry(i)) {
				return
			}
		}
	})
	ns, err := nh.Import(context.Background(), "takeover", carried, 0, exit)
	if err != nil {
		t.Fatal(err)
	}
	var rounds []uint64
	for i := base + 1; i < ns.log.Size(); i++ {
		e, err := ns.entry(i)
		if err != nil {
			t.Fatal(err)
		}
		var m proto.Message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			t.Fatal(err)
		}
		a, _ := m.Action()
		var tick struct {
			Round uint64 `json:"round"`
		}
		if a.Kind != "clock.tick" || a.Decode(&tick) != nil {
			t.Fatalf("entry %d after the takeover is a %s", i, a.Kind)
		}
		rounds = append(rounds, tick.Round)
	}
	if len(rounds) < 2 || rounds[0] != closes || rounds[len(rounds)-1] != 2000 || ns.st.Round != 2000 {
		t.Fatalf("the new host's ticks before it serves the swarm are at %v (its round %d), want the window's close "+
			"at %d first and drand's latest, 2000, last", rounds, ns.st.Round, closes)
	}

	// A standby whose own copy checked the ticks doesn't check them again, and takes the swarm over as it would have.
	again, err := New(Config{Dir: t.TempDir(), Name: "standby.example", URL: sb.URL, Key: sbKey, DrandURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	as, err := again.Import(context.Background(), "takeover", carried, base-1, exit)
	if err != nil {
		t.Fatal(err)
	}
	// Each host's first tick names the state it took over; the ticks themselves are its own.
	first := func(s *Swarm) (root string) {
		e, err := s.entry(base + 1)
		if err != nil {
			t.Fatal(err)
		}
		var m proto.Message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			t.Fatal(err)
		}
		a, _ := m.Action()
		var tick struct {
			Root string `json:"root"`
		}
		if err := a.Decode(&tick); err != nil {
			t.Fatal(err)
		}
		return tick.Root
	}
	if got, want := first(as), first(ns); got != want || want == "" || as.st.Round != ns.st.Round {
		t.Fatalf("taken over with the ticks as checked, the swarm's state is %s at round %d, want %s at %d", got,
			as.st.Round, want, ns.st.Round)
	}
}

// TestATakeoverAfterItsTermTicksBeforeEndingIt: under a committee, a takeover slower than a term leaves the new host's
// term over before it serves. It logged epoch.end alone, which doesn't move the clock, so with every takeover that slow
// no tenure ticked, the clock froze, and no vote's window ever closed. It now ticks at its term's last round first.
func TestATakeoverAfterItsTermTicksBeforeEndingIt(t *testing.T) {
	chain := beacon.NewSigner([]byte("a late takeover"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := uint64(2000)
		if p := strings.TrimPrefix(r.URL.Path, "/public/"); p != "latest" {
			fmt.Sscan(p, &n)
		}
		fmt.Fprintf(w, `{"round":%d,"randomness":"00","signature":"%x"}`, n, chain.Sign(n))
	}))
	defer srv.Close()
	at := func(round uint64) drand.Beacon {
		return drand.Beacon{Round: round, Signature: hex.EncodeToString(chain.Sign(round))}
	}
	old, err := New(Config{Dir: t.TempDir(), Name: "old.example", URL: "http://old.example", Key: proto.NewKey(),
		AllowCreate: true, DisableTicks: true, DrandURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	keys, sbs := map[string][]byte{}, []state.Standby{}
	for _, name := range []string{"member-a", "member-b"} {
		key := proto.NewKey()
		pub := ed25519.PrivateKey(key).Public().(ed25519.PublicKey)
		vkey, err := sumdbnote.NewEd25519VerifierKey(name, pub)
		if err != nil {
			t.Fatal(err)
		}
		keys[name] = key
		sbs = append(sbs, state.Standby{Name: name, URL: "http://" + name + ".example", Key: proto.DIDKey(pub), VKey: vkey})
	}
	g, err := proto.NewMessage("", state.Genesis{Kind: "swarm.genesis", Name: "late", Goal: "Take it over late",
		Join: state.Join{Mode: "open"}, HostKey: old.HostKey(), Rules: 5,
		Policy: state.Policy{Voting: "all", Standbys: sbs, Committee: &state.Committee{EpochRounds: 20},
			Beacon: &state.Beacon{ChainHash: strings.Repeat("0b", 32), PublicKey: chain.PublicKeyHex(), Period: 3,
				Scheme: beacon.Scheme}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&g, proto.Meta{Author: "founder", N: 1}, proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	s, err := old.Create(g)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.tickAt(at(1000)); err != nil {
		t.Fatal(err)
	}
	if err := s.endTerm(context.Background(), at(1020)); err != nil || s.st.Moving == nil {
		t.Fatalf("the first host's term didn't end at round 1020: %v", err)
	}
	next := *s.st.Moving
	base := s.log.Size()
	root, err := s.log.Root(base)
	if err != nil {
		t.Fatal(err)
	}
	exit, err := proto.NewMessage(s.ID, map[string]any{"oas": "host.exit", "swarm": s.ID, "tenure": 1,
		"base_size": base, "base_root": base64.StdEncoding.EncodeToString(root[:]), "target": next,
		"signatures": []proto.Message{}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&exit, proto.Meta{Swarm: s.ID, Author: next.Name, N: 1}, keys[next.Name]); err != nil {
		t.Fatal(err)
	}

	// The next member's term is rounds 1020 to 1040; drand is at 2000 when it takes over.
	nh, err := New(Config{Dir: t.TempDir(), Name: next.Name + ".example", URL: next.URL, Key: keys[next.Name],
		DrandURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ns, err := nh.Import(context.Background(), "late", func(yield func(Entry, error) bool) {
		for i := range base {
			if !yield(s.entry(i)) {
				return
			}
		}
	}, 0, exit)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i := base + 1; i < ns.log.Size(); i++ {
		e, err := ns.entry(i)
		if err != nil {
			t.Fatal(err)
		}
		var m proto.Message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			t.Fatal(err)
		}
		a, _ := m.Action()
		var x struct {
			Round uint64 `json:"round"`
		}
		if err := a.Decode(&x); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %d", a.Kind, x.Round))
	}
	want := "[clock.tick 1039 epoch.end 2000]"
	if fmt.Sprint(got) != want || ns.st.Round != 1039 {
		t.Fatalf("the new host logged %v with its clock at %d, want %s", got, ns.st.Round, want)
	}
}

// TestARetiredSwarmSavesNoHandovers: a swarm's handovers are built in the background (from Finalize, or a read of its
// records), and a build can end after the host retired the swarm and moved its folder aside. Its save went to the
// folder's old path, which is the next tenure's once the host takes the swarm over again there: the retired tenure's
// list, short of a handover the next tenure logged, replaced that tenure's, and a restart served light clients the
// shorter one.
func TestARetiredSwarmSavesNoHandovers(t *testing.T) {
	h, err := New(Config{Dir: t.TempDir(), Name: "retire.example", URL: "http://retire.example", Key: proto.NewKey(),
		AllowCreate: true, DisableTicks: true, DrandURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	genesis := func(goal string) proto.Message {
		t.Helper()
		g, err := proto.NewMessage("", state.Genesis{Kind: "swarm.genesis", Name: "handovers", Goal: goal,
			Join: state.Join{Mode: "open"}, HostKey: h.HostKey(), Rules: 3, Policy: state.Policy{Voting: "all"}}, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Sign(&g, proto.Meta{Author: "founder", N: 1}, proto.NewKey()); err != nil {
			t.Fatal(err)
		}
		return g
	}
	old, err := h.Create(genesis("The tenure it hands on"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Retire("handovers"); err != nil {
		t.Fatal(err)
	}
	// The swarm's folder holds the next tenure now, as when the host takes the swarm over again at a later turn, with a
	// handover logged past anything the retired tenure's log holds.
	next, err := h.Create(genesis("The tenure it takes over later"))
	if err != nil {
		t.Fatal(err)
	}
	if next.dir != old.dir {
		t.Fatalf("the next tenure's folder is %s, not the retired one's old path %s", next.dir, old.dir)
	}
	kept := []byte(`[{"checkpoint":"the next tenure's key change","leaves":[],"entry":99}]`)
	path := filepath.Join(next.dir, "handovers.json")
	if err := os.WriteFile(path, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	// The retired swarm's build, started before it retired, ends now.
	if _, err := old.buildHandovers(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, kept) {
		t.Fatalf("the retired swarm's late build left the next tenure's handovers.json as %q (%v), want %q", raw, err,
			kept)
	}
}

// TestStagedMessagesAreAllStoredOrTheImportFails: an import writes the carried messages several at a time, and waits
// for every one before it moves its folder into place. One it can't store fails it.
func TestStagedMessagesAreAllStoredOrTheImportFails(t *testing.T) {
	dir := t.TempDir()
	w := stageMsgs(dir)
	const n = 200
	raw := func(i int) []byte { return fmt.Appendf(nil, "message %d", i) }
	for i := range n {
		w.write(fmt.Appendf(nil, "leaf %d", i), raw(i))
	}
	if err := w.wait(); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		got, err := os.ReadFile(filepath.Join(dir, hex.EncodeToString(fmt.Appendf(nil, "leaf %d", i))))
		if err != nil || !bytes.Equal(got, raw(i)) {
			t.Fatalf("message %d is stored as %q (%v)", i, got, err)
		}
	}
	// One name of many is taken by a folder, which can't be written as a file.
	bad := t.TempDir()
	if err := os.Mkdir(filepath.Join(bad, hex.EncodeToString([]byte("leaf 3"))), 0o755); err != nil {
		t.Fatal(err)
	}
	w = stageMsgs(bad)
	for i := range n {
		w.write(fmt.Appendf(nil, "leaf %d", i), raw(i))
	}
	if err := w.wait(); err == nil || w.wait() == nil {
		t.Fatal("a message that can't be stored didn't fail the import")
	}
}
