package e2e

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/relay"
	"github.com/earakely-scale/OpenAgentSwarm/internal/standby"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// reconfigure rewrites a membership's config and reopens its bridge.
func reconfigure(t *testing.T, b *bridge.Bridge, change func(*bridge.Config)) *bridge.Bridge {
	t.Helper()
	cfg := b.Config()
	change(&cfg)
	if err := bridge.WriteConfig(b.Dir, cfg); err != nil {
		t.Fatal(err)
	}
	nb, err := bridge.Open(b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return nb
}

// TestExitToTheStandby kills a swarm's host while a member has a message waiting. With nobody stepping in, the
// bridges find the host stalled, agree on a base through the relay, and two-thirds of the voting principals sign an
// exit; the standby carries the log over and becomes the host; every bridge re-points, the waiting message lands,
// and a claim made before the failure keeps its log position.
func TestExitToTheStandby(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	drandURL := fakeDrand(t)
	hostCtx, killHost := context.WithCancel(ctx)
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	go r.h.Run(hostCtx)
	rl, err := relay.Open(t.TempDir(), "relay-1", drandURL)
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(rl.Handler())
	t.Cleanup(relaySrv.Close)
	sa, saURL, stopA := startStandby(t, ctx, "standby-a", drandURL)
	defer stopA()
	info := sa.Info()
	sb := state.Standby{Name: info.Name, URL: info.URL, Key: info.Key, VKey: info.VKey}
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000,
		Standbys: []state.Standby{sb}, Relay: &state.Relay{Name: rl.Name(), URL: relaySrv.URL, VKey: rl.VKey()}})
	if _, err := standby.Add(ctx, sa.Dir, url+"#"+id); err != nil {
		t.Fatal(err)
	}
	quick := func(b *bridge.Bridge) *bridge.Bridge {
		b = reconfigure(t, b, func(c *bridge.Config) { c.StallAfter = "2s" })
		b.RelayEvery, b.RelayAfter, b.CheckpointEvery = 300*time.Millisecond, 2*time.Second, 300*time.Millisecond
		go b.Follow(ctx)
		return b
	}
	fb := quick(member(t, url, id, "founder", founder, r.url, ""))
	alice := quick(joined(t, ctx, url, id, "alice", r.url, t.TempDir()))
	bob := quick(joined(t, ctx, url, id, "bob", r.url, t.TempDir()))
	mk := func() string {
		t.Helper()
		res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "a starter", "starter": true}, "", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return state.ShortID("t-", res.ID)
	}
	for _, b := range []*bridge.Bridge{alice, bob} {
		task := mk()
		if _, err := b.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
			t.Fatal(err)
		}
		tk := waitTask(t, b, task, "claimed")
		if _, err := b.Send(ctx, map[string]any{"oas": "task.submit", "task": task, "claim": tk.Claim, "summary": "hi"},
			"", nil, ""); err != nil {
			t.Fatal(err)
		}
		waitTask(t, fb, task, "submitted")
		if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": task, "decision": "accept"}, "", nil,
			""); err != nil {
			t.Fatal(err)
		}
	}
	// Alice holds a claim when the host dies; its fence token is its log index.
	open := mk()
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.claim", "task": open}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	claim := waitTask(t, alice, open, "claimed").Claim
	if _, err := bob.Send(ctx, map[string]any{"oas": "msg.post"}, "before the outage", nil, ""); err != nil {
		t.Fatal(err)
	}
	var base int64
	for i := 0; i < 200 && base == 0; i++ {
		fb.CheckCheckpoint(ctx)
		_, base = fb.FinalCheckpoint()
		time.Sleep(50 * time.Millisecond)
	}
	for i := 0; i < 200 && standbyCosigned(t, saURL, id) < base; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if base == 0 || standbyCosigned(t, saURL, id) < base {
		t.Fatalf("the standby never caught up with %d before the outage", base)
	}
	before := fb.EntriesUpTo(base)

	// The host dies. Bob's next message can't reach it and goes to the relay; the rest happens on its own.
	killHost()
	r.srv.CloseClientConnections()
	r.srv.Close()
	start := time.Now()
	if _, err := bob.Send(ctx, map[string]any{"oas": "msg.post"}, "is the host down?", nil, ""); err == nil ||
		!strings.Contains(err.Error(), "on the relay") {
		t.Fatalf("a message to a dead host should go to the relay: %v", err)
	}
	for _, b := range []*bridge.Bridge{fb, alice, bob} {
		for i := 0; i < 400 && b.State().Tenure == 0; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if b.State().Tenure != 1 {
			st := b.Status()
			t.Fatalf("%s never left the dead host: alarms %v; entries %v, relay %v, base %d", b.Config().Agent, alarms(b),
				st["entries"], st["relay"], base)
		}
	}
	t.Logf("every bridge followed the standby %s after the host died", time.Since(start).Round(time.Millisecond))

	for _, b := range []*bridge.Bridge{fb, alice, bob} {
		st := b.State()
		if st.HostKey != sb.Key || len(st.Policy.Standbys) != 0 {
			t.Fatalf("%s: the standby should be the host now: %+v", b.Config().Agent, st.Policy)
		}
		after := b.EntriesUpTo(base)
		for i := range before {
			if after[i].ID != before[i].ID {
				t.Fatalf("%s: entry %d changed across the exit", b.Config().Agent, i)
			}
		}
		if !strings.HasPrefix(b.Config().SwarmURL, saURL) {
			t.Fatalf("%s still follows %s", b.Config().Agent, b.Config().SwarmURL)
		}
	}
	// Bob's waiting message lands on the new host.
	for i := 0; i < 200; i++ {
		found := false
		for _, e := range fb.EntriesUpTo(fb.State().Entries) {
			found = found || strings.Contains(string(e.Message), "is the host down?")
		}
		if found {
			break
		}
		if i == 199 {
			t.Fatal("bob's waiting message never reached the new host")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Alice's claim from before the failure keeps its log position, and her work is accepted on the new host.
	tk, _ := alice.Task(open)
	if tk.Status != "claimed" || tk.Claim != claim {
		t.Fatalf("alice's claim moved across the exit: %+v (was %d)", tk, claim)
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.submit", "task": open, "claim": claim, "summary": "done"},
		"", nil, ""); err != nil {
		t.Fatalf("submitting on the new host with the old claim: %v", err)
	}
	waitTask(t, fb, open, "submitted")
	if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": open, "decision": "accept"}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	waitTask(t, bob, open, "accepted")
	agree := false
	for i := 0; i < 100 && !agree; i++ {
		a, b, f := alice.State(), bob.State(), fb.State()
		agree = a.Entries == b.Entries && b.Entries == f.Entries && a.Root() == b.Root() && b.Root() == f.Root()
		time.Sleep(50 * time.Millisecond)
	}
	if !agree {
		t.Fatal("the bridges disagree on the state after the exit")
	}
}

// TestHostMoveByVote moves a working host to its standby by vote: once the move passes, the old host's log is
// frozen, the standby takes over with no signatures, and every bridge follows it with claims intact.
func TestHostMoveByVote(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	drandURL := fakeDrand(t)
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	go r.h.Run(ctx)
	sa, saURL, stopA := startStandby(t, ctx, "standby-a", drandURL)
	defer stopA()
	info := sa.Info()
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000,
		Standbys: []state.Standby{{Name: info.Name, URL: info.URL, Key: info.Key, VKey: info.VKey}}})
	if _, err := standby.Add(ctx, sa.Dir, url+"#"+id); err != nil {
		t.Fatal(err)
	}
	start := func(b *bridge.Bridge) *bridge.Bridge {
		b.RelayEvery, b.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
		go b.Follow(ctx)
		return b
	}
	fb := start(member(t, url, id, "founder", founder, r.url, ""))
	alice := start(joined(t, ctx, url, id, "alice", r.url, t.TempDir()))
	res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "a starter", "starter": true}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	task := state.ShortID("t-", res.ID)
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	claim := waitTask(t, alice, task, "claimed").Claim

	proposed, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{
		"type": "host.move", "value": "standby-a"}, "rationale": "moving to a bigger machine"}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fb.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": state.ShortID("p-", proposed.ID),
		"choice": "yes"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*bridge.Bridge{fb, alice} {
		for i := 0; i < 400 && b.State().Tenure == 0; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if st := b.State(); st.Tenure != 1 || st.HostKey != info.Key || st.Moving != nil {
			t.Fatalf("%s didn't follow the move: tenure %d, alarms %v", b.Config().Agent, st.Tenure, alarms(b))
		}
		if !strings.HasPrefix(b.Config().SwarmURL, saURL) {
			t.Fatalf("%s still follows %s", b.Config().Agent, b.Config().SwarmURL)
		}
	}
	tk, _ := alice.Task(task)
	if tk.Status != "claimed" || tk.Claim != claim {
		t.Fatalf("alice's claim moved: %+v (was %d)", tk, claim)
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.submit", "task": task, "claim": claim, "summary": "done"},
		"", nil, ""); err != nil {
		t.Fatalf("submitting on the new host: %v", err)
	}
	waitTask(t, fb, task, "submitted")
}
