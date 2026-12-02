//go:build faults

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// logged is an entry of a bridge's log: its index, kind, author and text.
type logged struct {
	index        int64
	kind, author string
	text         string
	target       string // a host.exit's
}

func loggedEntries(b *bridge.Bridge) []logged {
	var out []logged
	for i, e := range b.Entries(0, 1<<20) {
		var m proto.Message
		if json.Unmarshal(e.Raw, &m) != nil {
			continue
		}
		a, _ := m.Action()
		meta, _ := m.SwarmMeta()
		l := logged{index: int64(i), kind: a.Kind, author: meta.Author, text: m.Text()}
		if a.Kind == "host.exit" {
			var x struct {
				Target struct{ Name string } `json:"target"`
			}
			a.Decode(&x)
			l.target = x.Target.Name
		}
		out = append(out, l)
	}
	return out
}

// TestChaosCommitteeForcedInclusion has the committee's current leader refuse one member's messages, and not log them
// from the relay either. Her post goes to the relay. The next leader, taking the swarm over, logs it before anything
// of its own: right after its host.exit, before its first clock entry. No bridge holds the new leader a censor.
func TestChaosCommitteeForcedInclusion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := startCommittee(t, ctx, true)
	start := func(b *bridge.Bridge) *bridge.Bridge {
		b.RelayEvery, b.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
		return b
	}
	fb := start(member(t, c.url, c.id, "founder", c.founder, c.genesis.url, ""))
	until := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s; founder's alarms %v", what, alarms(fb))
	}
	until("the first leader", 60*time.Second, func() bool { return fb.State().Tenure >= 1 })
	alice := start(joinThrough(t, ctx, fb, c.id, "alice"))
	sendThrough(t, ctx, alice, map[string]any{"oas": "msg.post"}, "alice is here")
	sendThrough(t, ctx, fb, map[string]any{"oas": "msg.post"}, "welcome")

	// Withhold alice at the leader serving now, once its tenure has a tick after her join that a final checkpoint
	// covers, so her bridge can prove her membership to the relay. A handoff in between starts it over.
	canRelay := func() bool {
		st := fb.State()
		if st.Moving != nil || !strings.HasPrefix(alice.Config().SwarmURL, hostOf(fb)) {
			return false
		}
		_, final := alice.FinalCheckpoint()
		joined, exit := int64(-1), int64(-1)
		for _, l := range loggedEntries(alice) {
			switch {
			case l.kind == "member.join" && l.author == "alice":
				joined = l.index
			case l.kind == "host.exit":
				exit = l.index
			case l.kind == "clock.tick" && joined >= 0 && l.index > exit && l.index > joined && final > l.index:
				return true
			}
		}
		return false
	}
	handle := c.url[strings.LastIndex(c.url, "/s/")+3:]
	var tenure int
	withholder := -1
	for attempt := 0; ; attempt++ {
		until("a tick alice can prove her membership with", 60*time.Second, canRelay)
		tenure, withholder = fb.State().Tenure, -1
		for i, u := range c.urls {
			if u == hostOf(fb) {
				withholder = i
			}
		}
		sw := c.members[withholder].Host.FaultSwarm(handle)
		if sw == nil {
			t.Fatalf("%s serves no swarm %s", c.members[withholder].Info().Name, handle)
		}
		sw.Refuse("alice", true)
		// The bridge answers that the host didn't log it and the relay holds it.
		_, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "withheld by the leader", nil, "")
		if err != nil && strings.Contains(err.Error(), "on the relay as entry") {
			break
		}
		if err == nil {
			t.Fatal("the withholding leader logged alice's post")
		}
		sw.Refuse("alice", false)
		if attempt == 20 {
			t.Fatalf("alice's post didn't reach the relay: %v", err)
		}
		t.Logf("withholding at %s: %v; again", c.members[withholder].Info().Name, err)
		sendThrough(t, ctx, fb, map[string]any{"oas": "msg.post"}, "a tick, please")
	}
	until("alice's withheld post in the log", 90*time.Second, func() bool {
		for _, l := range loggedEntries(fb) {
			if l.text == "withheld by the leader" {
				return true
			}
		}
		return false
	})
	entries := loggedEntries(fb)
	at := -1
	for i, l := range entries {
		if l.text == "withheld by the leader" {
			at = i
		}
	}
	exit := -1
	for i := at - 1; i >= 0; i-- {
		if k := entries[i].kind; k == "host.exit" {
			exit = i
			break
		} else if k == "clock.tick" || k == "epoch.end" || k == "checkpoint.final" {
			t.Fatalf("alice's post is entry %d, after the %s at %d: the new host's clock moved first", at, k, i)
		}
	}
	if exit < 0 || entries[exit].target == c.members[withholder].Info().Name {
		t.Fatalf("alice's post at entry %d follows no takeover by another member (exit at %d)", at, exit)
	}
	if fb.State().Tenure <= tenure {
		t.Fatalf("still tenure %d", fb.State().Tenure)
	}

	for _, b := range []*bridge.Bridge{fb, alice} {
		for _, a := range alarms(b) {
			if strings.Contains(a, "took the swarm over without logging") || strings.Contains(a, "FORK") {
				t.Fatalf("%s raised %q", b.Config().Agent, a)
			}
		}
	}
	t.Logf("withheld at %s (tenure %d); logged at entry %d, right after %s's host.exit at %d", c.members[withholder].
		Info().Name, tenure, at, entries[exit].target, exit)
}
