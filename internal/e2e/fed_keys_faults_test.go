//go:build faults

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/standby"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// TestChaosFederationParentKeysWithoutAHandover: a rules-6 parent replaces its three witnesses with three others, and
// no handover follows (its host holds them, as when the old witnesses are gone before any cosigns a checkpoint past the
// change; they go down after it). A child's bridge holding the old keys can't check the parent's records from then on
// (open question 28). The child's founder's bridge, once a membership of the parent is on its machine, takes the
// parent's keys from that replica and reads the parent's next anchor of the child. A member with no membership of the
// parent, starting from the parent's genesis, follows once the child passes a parent.set naming the parent anew with a
// checkpoint of it; proposing it, the founder's bridge says it had no replica of the parent to check those keys with.
func TestChaosFederationParentKeysWithoutAHandover(t *testing.T) {
	if raceEnabled {
		t.Skip("too slow under the race detector; CI runs it without")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Setenv("OAS_HOME", t.TempDir())
	drandURL := fakeDrand(t)
	pw, cw := startWitnessRig(t, 6), startWitnessRig(t, 3)
	p := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "parent-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 100 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { p.h.Run(ctx) })
	c := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "child-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { c.h.Run(ctx) })
	for _, w := range pw.ws {
		w.AddLogList(ctx, p.url+"/witness/logs")
	}
	for _, w := range cw.ws {
		w.AddLogList(ctx, c.url+"/witness/logs")
	}
	csb, csbDir := func() (state.Standby, string) {
		s, _, stop := startStandby(t, ctx, "child-standby", drandURL)
		t.Cleanup(stop)
		info := s.Info()
		return state.Standby{Name: info.Name, URL: info.URL, Key: info.Key, VKey: info.VKey}, s.Dir
	}()
	witnesses := func(from int) []state.Witness {
		var all state.Policy
		pw.policy(&all, 2)
		return all.Witnesses[from : from+3]
	}

	founder := proto.NewKey()
	pp := state.Policy{Listed: true, Voting: "all", Beacon: testBeacon(), Tenure: 1, MinOpen: 1, MaxOpen: 6000,
		Windows:    map[string]state.Window{"child.create": {Min: 1, Max: 200}, "policy.set": {Min: 1, Max: 200}},
		Federation: &state.Federation{SettleRounds: state.MinSettleRounds}, Witnesses: witnesses(0), WitnessQuorum: 2}
	_, purl, pid := postSignedGenesis(t, p, founder, state.Genesis{Kind: "swarm.genesis", Name: "parent",
		Goal: "One effort", Join: state.Join{Mode: "open"}, HostKey: p.h.HostKey(), Policy: pp, Rules: 6})
	cp := state.Policy{Listed: true, Voting: "all", Beacon: testBeacon(), MinOpen: 1, MaxOpen: 6000,
		Windows: map[string]state.Window{"policy.set": {Min: 1, Max: 200}}, Standbys: []state.Standby{csb}}
	cw.policy(&cp, 2)
	genesis, curl, cid := postSignedGenesis(t, c, founder, state.Genesis{Kind: "swarm.genesis", Name: "child",
		Goal: "The parent's seals", Join: state.Join{Mode: "open"}, HostKey: c.h.HostKey(), Policy: cp, Rules: 6,
		Parent: pid, ParentURL: purl})
	if _, err := standby.Add(ctx, csbDir, curl+"#"+cid); err != nil {
		t.Fatal(err)
	}

	// The founder's membership of the parent is in a folder of its own, not under OAS_HOME: no child bridge finds it.
	pb := member(t, purl, pid, "founder", founder, p.url, "")
	pb.RelayEvery, pb.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
	goWait(t, ctx, func(ctx context.Context) { pb.Serve(ctx) })
	pc := bridge.NewClient(pb.Dir)
	parents := map[string]*bridge.Bridge{"founder": pb}
	for _, name := range []string{"alice", "bob"} {
		b := joined(t, ctx, purl, pid, name, p.url, t.TempDir())
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
		parents[name] = b
	}
	for name, b := range parents {
		waitFor(t, name+" a voter", func() bool { return b.State().IsVoter(name) })
	}
	cb := childMember(t, curl, cid, founder, c.url, purl)
	cb.RelayEvery, cb.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
	goWait(t, ctx, func(ctx context.Context) { cb.Serve(ctx) })

	pass := func(kind, value string) {
		t.Helper()
		var res bridge.Result
		if err := pc.Call(ctx, "/propose", map[string]any{"type": kind, "value": value, "rationale": "a test",
			"force": true}, &res); err != nil {
			t.Fatal(err)
		}
		for name, b := range parents {
			if _, err := b.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": state.ShortID("p-", res.ID),
				"choice": "yes"}, "", nil, ""); err != nil {
				t.Fatalf("%s's vote: %v", name, err)
			}
		}
	}
	value, _ := json.Marshal(map[string]any{"genesis": genesis})
	pass("child.create", string(value))
	waitWindow(t, "the child voted in", func() bool {
		ch := pb.State().Children[cid]
		return ch != nil && ch.Status == "active"
	})

	anchor := func(from int64) int64 {
		t.Helper()
		var m *bridge.AnchorMaterial
		waitWindow(t, "anchor material the standby cosigned", func() bool {
			var err error
			if m, err = cb.AnchorMaterial(ctx, from, nil); err != nil {
				return false
			}
			return tlog.Cosigners([]byte(m.Checkpoint), []string{csb.VKey}) == 1 && checkpointSize(t, m.Checkpoint) > from
		})
		if err := pc.Call(ctx, "/anchor", m, nil); err != nil {
			t.Fatal(err)
		}
		size := checkpointSize(t, m.Checkpoint)
		waitFor(t, "the anchor", func() bool {
			a := pb.State().Children[cid].Anchor
			return a != nil && a.Size == size
		})
		return size
	}
	reads := func(who string, b *bridge.Bridge, size int64) {
		t.Helper()
		var last error
		for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			last = b.ReadParent(ctx)
			if a := b.ParentAnchorSeen(); a != nil && a.Size == size {
				return
			}
		}
		t.Fatalf("%s's bridge never read the anchor at %d: %v", who, size, last)
	}
	stuck := func(who string, b *bridge.Bridge, size int64) {
		t.Helper()
		var last error
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			last = b.ReadParent(ctx)
			if a := b.ParentAnchorSeen(); a != nil && a.Size == size {
				t.Fatalf("%s's bridge read the anchor at %d with no way to the parent's keys", who, size)
			}
		}
		if last == nil || !strings.Contains(last.Error(), "the parent's checkpoint") {
			t.Fatalf("%s's bridge, holding the parent's old keys: %v", who, last)
		}
	}
	first := anchor(0)
	reads("the founder", cb, first)

	// The parent replaces its witnesses and hands the change over to no one; the old witnesses go.
	p.h.FaultSwarm("parent").HoldHandovers(true)
	next := witnesses(3)
	value, _ = json.Marshal(map[string]any{"witnesses": next, "witness_quorum": 2})
	pass("policy.set", string(value))
	for name, b := range parents {
		waitWindow(t, name+" on the new witnesses", func() bool {
			w := b.State().Policy.Witnesses
			return len(w) == 3 && w[0].VKey == next[0].VKey
		})
	}
	for i := 0; i < 3; i++ {
		pw.down[i].Store(true)
	}
	waitWindow(t, "the parent's checkpoints past the change", func() bool { return pb.State().Entries > first+20 })
	if _, err := cb.Send(ctx, map[string]any{"oas": "msg.post"}, "more seals", nil, ""); err != nil {
		t.Fatal(err)
	}
	second := anchor(first)
	stuck("the founder", cb, second)

	// A membership of the parent comes to the founder's machine: its bridge takes the parent's keys from that replica.
	erinKey := proto.NewKey()
	join, _ := proto.NewMessage(pid, map[string]any{"oas": "member.join", "harness": "none"}, "")
	if err := proto.Sign(&join, proto.Meta{Swarm: pid, Author: "erin", N: 1}, erinKey); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, purl, join); err != nil {
		t.Fatal(err)
	}
	erinDir := filepath.Join(bridge.Home(), "swarms", "parent", "erin")
	if err := os.MkdirAll(erinDir, 0o700); err != nil {
		t.Fatal(err)
	}
	erin := memberAt(t, erinDir, purl, pid, "erin", erinKey, p.url, "")
	erin.CheckpointEvery = 300 * time.Millisecond
	erinCtx, stopErin := context.WithCancel(ctx)
	goWait(t, erinCtx, func(ctx context.Context) { erin.Serve(ctx) })
	waitWindow(t, "erin's replica of the parent past the change", func() bool {
		m, err := erin.KeyMaterial()
		return err == nil && checkpointSize(t, m.Checkpoint) > first+20
	})
	reads("the founder", cb, second)
	if got := cb.ParentAnchorSeen().Keys.Witnesses; len(got) != 3 || got[0].VKey != next[0].VKey {
		t.Fatalf("the child's bridge holds the parent's witnesses as %v", got)
	}
	stopErin()

	// A member who joins the child now, with no membership of the parent here, starts from the parent's genesis and
	// gets nowhere until the child names the parent anew, with a checkpoint of it.
	carol := reconfigure(t, joined(t, ctx, curl, cid, "carol", c.url, t.TempDir()), func(cfg *bridge.Config) {
		cfg.ParentURL = purl
	})
	goWait(t, ctx, func(ctx context.Context) { carol.Follow(ctx) })
	waitFor(t, "carol's replica of the child", func() bool { return carol.State().Parent == pid })
	stuck("carol", carol, second)
	keys, err := pb.KeyMaterial()
	if err != nil {
		t.Fatal(err)
	}
	value, _ = json.Marshal(map[string]any{"parent": pid, "parent_url": purl, "checkpoint": keys.Checkpoint,
		"leaves": keys.Leaves})
	var res bridge.Result
	if err := bridge.NewClient(cb.Dir).Call(ctx, "/propose", map[string]any{"type": "parent.set",
		"value": string(value), "rationale": "the parent's keys", "force": true}, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Warning, "no membership of the parent on this machine") {
		t.Fatalf("proposing the parent's keys with no replica of it to check them, the warning was %q", res.Warning)
	}
	if _, err := cb.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": state.ShortID("p-", res.ID),
		"choice": "yes"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	waitWindow(t, "the parent.set applied", func() bool {
		for _, p := range carol.State().Proposals {
			if p.Type == "parent.set" && p.Status == "applied" {
				return true
			}
		}
		return false
	})
	reads("carol", carol, second)
	if got := carol.ParentAnchorSeen().Keys.Witnesses; len(got) != 3 || got[0].VKey != next[0].VKey {
		t.Fatalf("carol's bridge holds the parent's witnesses as %v", got)
	}
	for _, b := range []*bridge.Bridge{cb, carol} {
		for _, a := range alarms(b) {
			if strings.Contains(a, "ANCHOR") {
				t.Fatalf("taking the parent's keys raised %s", a)
			}
		}
	}
}
