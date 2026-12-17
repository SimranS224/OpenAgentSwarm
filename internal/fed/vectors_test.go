package fed_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/conformance"
	"github.com/earakely-scale/OpenAgentSwarm/internal/fed"
	"github.com/earakely-scale/OpenAgentSwarm/internal/fed/fedtest"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

var update = flag.Bool("update", false, "rewrite the federation vectors in conformance/ from this code")

// anchorVector is a child checkpoint checked for an anchor under the keys a parent holds: its verdict, and when valid
// the keys the parent holds next and the checkpoint's state root.
type anchorVector struct {
	Name        string     `json:"name"`
	Child       string     `json:"child"`
	Keys        fed.Keys   `json:"keys"`
	Standbys    int        `json:"standbys"`
	Last        *lastCP    `json:"last,omitempty"`
	Checkpoint  string     `json:"checkpoint"`
	Consistency []string   `json:"consistency,omitempty"`
	Leaves      []fed.Leaf `json:"leaves"`
	Valid       bool       `json:"valid"`
	KeysAfter   *fed.Keys  `json:"keys_after,omitempty"`
	Parent      string     `json:"parent,omitempty"`
	State       string     `json:"state,omitempty"`
}

type lastCP struct {
	Size int64  `json:"size"`
	Root string `json:"root"`
}

// referenceVector is a cross-swarm reference checked under the parent's host key and witness rule.
type referenceVector struct {
	Name      string        `json:"name"`
	Reference fed.Reference `json:"reference"`
	HostKey   string        `json:"host_key"`
	Witnesses []string      `json:"witnesses"`
	Quorum    int           `json:"quorum"`
	Valid     bool          `json:"valid"`
	Found     *foundRef     `json:"found,omitempty"`
}

// foundRef is what a valid reference shows (fed.Found).
type foundRef struct {
	Parent      string `json:"parent"`
	Size        int64  `json:"size"`
	Task        string `json:"task"`
	ChildStatus string `json:"child_status"`
	ChildState  string `json:"child_state"`
	ChildSize   int64  `json:"child_size"`
}

// forkVector is fork evidence checked under the keys a parent holds.
type forkVector struct {
	Name        string   `json:"name"`
	Child       string   `json:"child"`
	Keys        fed.Keys `json:"keys"`
	A           string   `json:"a"`
	B           string   `json:"b"`
	Consistency []string `json:"consistency,omitempty"`
	Fork        bool     `json:"fork"`
}

func checkAnchorVector(v *anchorVector) error {
	got, err := fed.CheckAnchor(v.Child, v.Keys, v.Standbys, []byte(v.Checkpoint), v.Leaves)
	if err != nil {
		return err
	}
	if v.Last != nil {
		root, err := tlog.ParseHash(v.Last.Root)
		if err != nil {
			return err
		}
		if err := fed.Extends(v.Last.Size, root, got.Checkpoint, v.Consistency); err != nil {
			return err
		}
	}
	v.KeysAfter, v.Parent, v.State = &got.Keys, got.Parent, got.State
	return nil
}

func rootOf(signed []byte) string {
	text, _, _ := strings.Cut(string(signed), "\n\n")
	cp, err := tlog.ParseCheckpointText(text + "\n")
	if err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(cp.Root[:])
}

func TestFederationVectorsCurrent(t *testing.T) {
	var anchors []anchorVector
	add := func(name string, valid bool, v anchorVector) {
		t.Helper()
		v.Name = name
		err := checkAnchorVector(&v)
		if (err == nil) != valid {
			t.Fatalf("%s: valid %v, got %v", name, valid, err)
		}
		v.Valid = valid
		anchors = append(anchors, v)
	}
	c := fedtest.New(child, parent, "vectors", 3, 2, 2)
	c.Append("e", 5)
	k := c.Keys()
	first := c.Checkpoint(2, 1)
	base := anchorVector{Child: child, Keys: k, Standbys: 1, Checkpoint: string(first), Leaves: c.AnchorLeaves()}
	add("a first anchor", true, base)
	bad := func(name string, change func(v *anchorVector)) {
		v := base
		v.Leaves = append([]fed.Leaf(nil), base.Leaves...)
		change(&v)
		add(name, false, v)
	}
	bad("one witness short of the quorum", func(v *anchorVector) { v.Checkpoint = string(c.Checkpoint(1, 1)) })
	bad("no standby's cosignature", func(v *anchorVector) { v.Checkpoint = string(c.Checkpoint(3, 0)) })
	bad("the leaves out of order", func(v *anchorVector) { v.Leaves[0], v.Leaves[1] = v.Leaves[1], v.Leaves[0] })
	bad("a leaf changed", func(v *anchorVector) { v.Leaves[3].Value = []byte(`"oas1elsewhere"`) })
	bad("another child's id", func(v *anchorVector) { v.Child = "oas1" + strings.Repeat("c", 52) })
	bad("another host in the tenure held", func(v *anchorVector) {
		v.Keys.HostKey = fedtest.Key("host.example", "someone").DIDKey()
	})
	bad("a policy leaf cut to the fields rules 6 reads", func(v *anchorVector) { v.Leaves[2].Value = readPolicy(k) })
	later := fedtest.New(child, parent, "vectors", 3, 2, 2)
	later.Append("e", 5)
	laterPolicy(later)
	add("a later rules version's policy leaf, whole, its other fields unread", true, anchorVector{Child: child,
		Keys: k, Standbys: 1, Checkpoint: string(later.Checkpoint(2, 1)), Leaves: later.AnchorLeaves()})

	c.Append("more", 4)
	next := anchorVector{Child: child, Keys: k, Standbys: 1, Last: &lastCP{5, rootOf(first)},
		Checkpoint: string(c.Checkpoint(2, 1)), Consistency: c.Consistency(5), Leaves: c.AnchorLeaves()}
	add("an anchor extending the last", true, next)
	nv := next
	nv.Consistency = c.Consistency(4)
	add("a consistency proof from another size", false, nv)
	nv = next
	nv.Last = &lastCP{5, rootOf(c.Checkpoint(2, 1))}
	add("a last anchor this log doesn't extend", false, nv)
	nv = next
	nv.Last = &lastCP{9, rootOf(c.Checkpoint(2, 1))}
	nv.Consistency = nil
	add("an anchor of the size already anchored", false, nv)

	c.Host, c.Tenure = c.Standbys[0], 1
	c.Sync()
	c.Append("exit", 2)
	add("an exit to a standby the parent holds", true, anchorVector{Child: child, Keys: k, Standbys: 1,
		Checkpoint: string(c.Checkpoint(2, 2)), Leaves: c.AnchorLeaves()})
	add("an exit whose only standby cosignature is the new host's", false, anchorVector{Child: child, Keys: k,
		Standbys: 1, Checkpoint: string(c.Checkpoint(2, 1)), Leaves: c.AnchorLeaves()})
	stranger := fedtest.New(child, parent, "vectors", 3, 2, 2)
	stranger.Host, stranger.Tenure = fedtest.Key("evil.example", "evil"), 1
	stranger.Sync()
	stranger.Append("e", 3)
	add("an exit to a host no standby held", false, anchorVector{Child: child, Keys: k, Standbys: 1,
		Checkpoint: string(stranger.Checkpoint(2, 1)), Leaves: stranger.AnchorLeaves()})

	h := fedtest.New(child, parent, "vectors", 3, 2, 2)
	h.Append("e", 5)
	old := h.Witnesses
	fresh := []fedtest.Signer{fedtest.Key("n1.example", "n1"), fedtest.Key("n2.example", "n2"),
		fedtest.Key("n3.example", "n3")}
	h.Witnesses = fresh
	h.Sync()
	h.Witnesses = append(append([]fedtest.Signer{}, fresh...), old...)
	both, onlyNew := h.Checkpoint(5, 1), h.Checkpoint(3, 1)
	h.Witnesses = fresh
	add("new witnesses, handed over by both quorums", true, anchorVector{Child: child, Keys: k, Standbys: 1,
		Checkpoint: string(both), Leaves: h.AnchorLeaves()})
	add("new witnesses on their own word", false, anchorVector{Child: child, Keys: k, Standbys: 1,
		Checkpoint: string(onlyNew), Leaves: h.AnchorLeaves()})

	// Leaves no swarm's state writes, under a root that holds them: the anchor reads the child's leaves by their fields'
	// exact names, and its counts and strings by their JSON types, as the Python checker does. edit changes the child's
	// state map and may give one leaf as the vector carries it, raw, which checks in its canonical form.
	crafted := func(name string, valid bool, edit func(cc *fedtest.Child) (leaf int, raw []byte)) {
		t.Helper()
		cc := fedtest.New(child, parent, "vectors", 3, 2, 2)
		cc.Append("e", 5)
		leaf, raw := edit(cc)
		v := anchorVector{Child: child, Keys: cc.Keys(), Standbys: 1, Checkpoint: string(cc.Checkpoint(2, 1)),
			Leaves: cc.AnchorLeaves()}
		if raw != nil {
			v.Leaves[leaf].Value = raw
		}
		add(name, valid, v)
	}
	canon := func(v any) []byte {
		b, err := proto.Canonical(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	policy := func(cc *fedtest.Child) map[string]any {
		var p map[string]any
		if err := json.Unmarshal(cc.Policy(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	setPolicy := func(cc *fedtest.Child, edit func(p map[string]any)) (int, []byte) {
		p := policy(cc)
		edit(p)
		cc.State.Set("policy", canon(p))
		return 0, nil
	}
	entry := func(p map[string]any, field string, i int) map[string]any {
		return p[field].([]any)[i].(map[string]any)
	}
	var decoys []any
	for i := range 3 {
		d := fedtest.Key(fmt.Sprintf("d%d.example", i+1), fmt.Sprintf("decoy/%d", i))
		decoys = append(decoys, map[string]any{"name": d.Name, "url": "https://" + d.Name, "vkey": d.CosignVKey()})
	}
	crafted("a policy naming its witnesses only up to case names none", false, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { p["Witnesses"] = p["witnesses"]; delete(p, "witnesses") })
	})
	crafted("witnesses named exactly, and others under a key naming them up to case after them, are the exact ones",
		true, func(cc *fedtest.Child) (int, []byte) {
			p := policy(cc)
			exact := canon(p)
			p["Witnesses"] = decoys
			cc.State.Set("policy", canon(p))
			return 2, fmt.Appendf(nil, `%s,"Witnesses":%s}`, exact[:len(exact)-1], canon(decoys))
		})
	crafted("witnesses named exactly, and others under a key naming them under Unicode folding, which canonical order "+
		"puts after them, are the exact ones", true, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { p["witne\u017f\u017fes"] = decoys })
	})
	crafted("witnesses whose vkeys are named only up to case have none", false, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) {
			for i := range p["witnesses"].([]any) {
				w := entry(p, "witnesses", i)
				w["VKey"] = w["vkey"]
				delete(w, "vkey")
			}
		})
	})
	crafted("a standby whose key is named only up to case has none", true, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) {
			sb := entry(p, "standbys", 0)
			sb["Key"] = sb["key"]
			delete(sb, "key")
		})
	})
	crafted("a witness whose name is null has none", true, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { entry(p, "witnesses", 0)["name"] = nil })
	})
	crafted("a witness whose name isn't a string", false, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { entry(p, "witnesses", 0)["name"] = 5 })
	})
	crafted("standbys that aren't a list", false, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { p["standbys"] = false })
	})
	crafted("a negative witness quorum", false, func(cc *fedtest.Child) (int, []byte) {
		return setPolicy(cc, func(p map[string]any) { p["witness_quorum"] = -1 })
	})
	crafted("fields nothing reads hold any number a double holds, in any form", true,
		func(cc *fedtest.Child) (int, []byte) {
			setPolicy(cc, func(p map[string]any) {
				p["x"], p["y"] = 1.5, 1e21
				entry(p, "witnesses", 0)["weight"] = 0.25
			})
			v, _, _ := cc.State.Prove("policy")
			return 2, bytes.Replace(v, []byte("1e+21"), []byte("1e21"), 1)
		})
	crafted("a policy leaf that repeats a key", false, func(cc *fedtest.Child) (int, []byte) {
		return 2, append([]byte(`{"listed":true,`), cc.Policy()[1:]...)
	})
	crafted("a witness that repeats a key", false, func(cc *fedtest.Child) (int, []byte) {
		w := cc.Witnesses[0].Name
		return 2, bytes.Replace(cc.Policy(), []byte(`"name":"`+w+`"`), []byte(`"name":"x","name":"`+w+`"`), 1)
	})
	crafted("a parent leaf that isn't a string", false, func(cc *fedtest.Child) (int, []byte) {
		cc.State.Set("parent", []byte("false"))
		return 0, nil
	})
	tenure := func(n int, raw string) func(cc *fedtest.Child) (int, []byte) {
		return func(cc *fedtest.Child) (int, []byte) {
			cc.Tenure = n
			cc.Sync()
			if raw == "" {
				return 0, nil
			}
			return 1, []byte(raw)
		}
	}
	crafted("a tenure the parent holds", true, tenure(1, ""))
	crafted("a tenure written with a fraction isn't one", false, tenure(1, "1.0"))
	crafted("a tenure written with an exponent isn't one", false, tenure(1, "1e0"))
	crafted("a tenure past 2^53 isn't one", false, tenure(1<<53+2, ""))

	var forks []forkVector
	addFork := func(name string, want bool, v forkVector) {
		t.Helper()
		v.Name, v.Child, v.Keys = name, child, k
		err := fed.CheckFork(child, k, []byte(v.A), []byte(v.B), v.Consistency)
		if (err == nil) != want {
			t.Fatalf("%s: fork %v, got %v", name, want, err)
		}
		v.Fork = want
		forks = append(forks, v)
	}
	a := fedtest.New(child, parent, "vectors", 3, 2, 2)
	b := fedtest.New(child, parent, "vectors", 3, 2, 2)
	a.Append("e", 5)
	b.Append("e", 5)
	a.Append("a", 3)
	b.Append("b", 3)
	ca, cb := string(a.Checkpoint(2, 0)), string(b.Checkpoint(2, 0))
	addFork("two roots at one size", true, forkVector{A: ca, B: cb})
	addFork("one checkpoint twice", false, forkVector{A: ca, B: ca})
	b.Append("b", 4)
	cb2 := string(b.Checkpoint(2, 0))
	for _, m := range []int64{8} {
		p, _ := fed.ForkProof(m, b.Size(), b.Log)
		addFork("a larger checkpoint that doesn't extend", true, forkVector{A: ca, B: cb2, Consistency: fed.EncodeProof(p)})
	}
	small := fedtest.New(child, parent, "vectors", 3, 2, 2)
	small.Append("e", 4)
	p4, _ := fed.ForkProof(4, b.Size(), b.Log)
	addFork("a larger checkpoint extending a power-of-two size", false, forkVector{A: string(small.Checkpoint(2, 0)),
		B: cb2, Consistency: fed.EncodeProof(p4)})
	other := fedtest.New(child, parent, "vectors", 3, 2, 2)
	other.Append("x", 4)
	addFork("a larger checkpoint not extending a power-of-two size", true, forkVector{
		A: string(other.Checkpoint(2, 0)), B: cb2, Consistency: fed.EncodeProof(p4)})
	a.Append("a", 4)
	pa, _ := fed.ForkProof(8, a.Size(), a.Log)
	addFork("a checkpoint and its extension", false, forkVector{A: ca, B: string(a.Checkpoint(2, 0)),
		Consistency: fed.EncodeProof(pa)})
	addFork("a checkpoint short of its witness quorum", false, forkVector{A: string(a.Checkpoint(1, 0)), B: cb})

	var refs []referenceVector
	rp := fedtest.New(parent, "", "reference-parent", 3, 2, 1)
	rc := fedtest.New(child, parent, "reference-child", 3, 2, 1)
	rc.State.Set("tasks/t-c000000001", []byte(`{"id":"t-c000000001","origin":{"swarm":"`+parent+
		`","task":"t-p000000001"},"status":"accepted"}`))
	rc.State.Set("tasks/t-c000000002", []byte(`{"id":"t-c000000002","origin":{"swarm":"`+parent+
		`","task":"t-p000000009"},"status":"accepted"}`))
	rc.State.Set("tasks/t-c000000005", []byte(`{"id":"t-c000000005","origin":{"swarm":"`+parent+
		`","task":"t-p000000009"},"status":"accepted"}`))
	rc.State.Set("tasks/t-c000000006", []byte(`{"id":"t-c000000006","origin":{"swarm":"`+parent+
		`","task":"t-p000000006"},"status":"submitted"}`))
	rc.Append("e", 5)
	rp.State.Set("children/"+child, []byte(`{"id":"`+child+`","status":"active"}`))
	cite := func(pt, ct string) {
		rp.State.Set("tasks/"+pt, []byte(`{"citation":{"child":"`+child+`","size":5,"state":"`+rc.StateRoot()+
			`","task":"`+ct+`"},"id":"`+pt+`","status":"accepted"}`))
	}
	cite("t-p000000001", "t-c000000001")
	cite("t-p000000005", "t-c000000005") // a citation the parent's rules would have refused: the child task's origin
	cite("t-p000000006", "t-c000000006") // and status are checked again
	rp.State.Set("tasks/t-p000000002", []byte(`{"id":"t-p000000002","status":"open"}`))
	rp.Append("e", 7)
	rk := rp.Keys()
	rvkeys, rq := rk.WitnessRule()
	ref := fed.Reference{
		Parent: fed.ParentSide{Checkpoint: string(rp.Checkpoint(2, 0)), Leaves: rp.Leaves("children/"+child,
			"tasks/t-p000000001")},
		Child: fed.ChildSide{Swarm: child, Task: "t-c000000001", Leaf: rc.Leaves("tasks/t-c000000001")[0]},
	}
	addRef := func(name string, valid bool, r fed.Reference, host string, quorum int) {
		t.Helper()
		v := referenceVector{Name: name, Reference: r, HostKey: host, Witnesses: rvkeys, Quorum: quorum, Valid: valid}
		f, err := fed.VerifyReference(r, host, rvkeys, quorum)
		if (err == nil) != valid {
			t.Fatalf("%s: valid %v, got %v", name, valid, err)
		}
		if f != nil {
			v.Found = &foundRef{Parent: f.Parent, Size: f.Size, Task: f.Task, ChildStatus: f.ChildStatus,
				ChildState: f.ChildState, ChildSize: f.ChildSize}
		}
		refs = append(refs, v)
	}
	addRef("a parent task accepted on a citation of the child task", true, ref, rk.HostKey, rq)
	badRef := func(name string, change func(r *fed.Reference), host string, quorum int) {
		t.Helper()
		r := ref
		r.Parent.Leaves = append([]fed.Leaf(nil), ref.Parent.Leaves...)
		change(&r)
		addRef(name, false, r, host, quorum)
	}
	badRef("another host's key", func(*fed.Reference) {}, fedtest.Key("x.example", "x").DIDKey(), rq)
	badRef("short of the witness quorum", func(r *fed.Reference) { r.Parent.Checkpoint = string(rp.Checkpoint(1, 0)) },
		rk.HostKey, rq)
	badRef("the parent leaves in the other order", func(r *fed.Reference) {
		r.Parent.Leaves[0], r.Parent.Leaves[1] = r.Parent.Leaves[1], r.Parent.Leaves[0]
	}, rk.HostKey, rq)
	badRef("a parent leaf's value changed", func(r *fed.Reference) {
		r.Parent.Leaves[0].Value = []byte(`{"id":"` + child + `","status":"forked"}`)
	}, rk.HostKey, rq)
	badRef("a parent task not cited", func(r *fed.Reference) {
		r.Parent.Leaves[1] = rp.Leaves("tasks/t-p000000002")[0]
	}, rk.HostKey, rq)
	badRef("a child task done for another task", func(r *fed.Reference) {
		r.Child.Task, r.Child.Leaf = "t-c000000002", rc.Leaves("tasks/t-c000000002")[0]
	}, rk.HostKey, rq)
	for _, pc := range [][3]string{{"t-p000000005", "t-c000000005", "a cited child task done for another parent task"},
		{"t-p000000006", "t-c000000006", "a cited child task not accepted"}} {
		badRef(pc[2], func(r *fed.Reference) {
			r.Parent.Leaves[1] = rp.Leaves("tasks/" + pc[0])[0]
			r.Child.Task, r.Child.Leaf = pc[1], rc.Leaves("tasks/" + pc[1])[0]
		}, rk.HostKey, rq)
	}
	badRef("another child", func(r *fed.Reference) { r.Child.Swarm = "oas1" + strings.Repeat("d", 52) }, rk.HostKey,
		rq)
	badRef("a child task proved in another state than the cited one", func(r *fed.Reference) {
		rc.State.Set("tasks/t-c000000003", []byte(`{}`))
		r.Child.Leaf = rc.Leaves("tasks/t-c000000001")[0]
	}, rk.HostKey, rq)

	files := map[string][]byte{
		"fed/anchors.json": conformance.Encode(map[string]any{"format": conformance.Format, "kind": "child-anchor",
			"description": "Rules 6: child checkpoints checked for an anchor under the keys a parent holds (its host, " +
				"tenure, witness rule and standbys) and the standby cosignatures it needs, with the child's leaves an " +
				"anchor proves and, after a last anchor, a consistency proof from it; valid ones with the keys the " +
				"parent holds next, the parent the child names and the state root.",
			"vectors": anchors}),
		"fed/forks.json": conformance.Encode(map[string]any{"format": conformance.Format, "kind": "child-fork",
			"description": "Rules 6: fork evidence, two checkpoints of the tenure a parent holds, valid under its keys, " +
				"that no consistency proof joins; the path's first hash is the subtree at the smaller size, also where " +
				"that size is a power of two.",
			"vectors": forks}),
		"fed/references.json": conformance.Encode(map[string]any{"format": conformance.Format,
			"kind": "child-reference", "description": "Rules 6: cross-swarm references, checked offline under the " +
				"parent's host key and witness rule alone (fed.VerifyReference): a parent checkpoint and its " +
				"children/<child> and tasks/<task> leaves, and the child task's leaf under the state root the parent " +
				"task's citation names; valid ones with what they show.",
			"vectors": refs}),
	}
	if err := conformance.Sync("../../conformance", files, *update, "fed"); err != nil {
		t.Fatal(err)
	}
}
