package e2e

import (
	"context"
	"fmt"
	"net/http"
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

// committeeRig is a rules-5 swarm hosted by a committee of three standbys, made on a genesis host that hands it to
// the first epoch's leader at its first clock entry. The fake drand runs ten rounds a second, so an epoch of
// committeeEpoch rounds lasts committeeEpoch/10 seconds.
type committeeRig struct {
	url, id  string
	founder  []byte
	relay    *relay.Relay
	genesis  *hostRig
	members  []*standby.Standby
	urls     []string
	stops    []context.CancelFunc
	drandURL string
}

const committeeEpoch = 80

// startCommittee starts the rig, with a relay the policy names if withRelay.
func startCommittee(t *testing.T, ctx context.Context, withRelay bool) *committeeRig {
	t.Helper()
	c := &committeeRig{drandURL: fakeDrand(t)}
	var named *state.Relay
	if withRelay {
		rl, err := relay.Open(t.TempDir(), "relay-1", c.drandURL)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(rl.Handler())
		t.Cleanup(srv.Close)
		c.relay, named = rl, &state.Relay{Name: rl.Name(), URL: srv.URL, VKey: rl.VKey()}
	}
	c.genesis = startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(),
		DrandURL: c.drandURL, AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { c.genesis.h.Run(ctx) })
	var sbs []state.Standby
	for _, name := range []string{"member-a", "member-b", "member-c"} {
		s, url, stop := startStandby(t, ctx, name, c.drandURL)
		t.Cleanup(stop)
		info := s.Info()
		sbs = append(sbs, state.Standby{Name: info.Name, URL: info.URL, Key: info.Key, VKey: info.VKey})
		c.members, c.urls, c.stops = append(c.members, s), append(c.urls, url), append(c.stops, stop)
	}
	founder := proto.NewKey()
	c.founder = founder
	c.url, c.id = createSwarmRules(t, c.genesis, founder, state.Policy{Listed: true, Voting: "all",
		Standbys: sbs, Relay: named, Committee: &state.Committee{EpochRounds: committeeEpoch, HandoffRounds: 40}}, 5)
	for _, s := range c.members {
		if _, err := standby.Add(ctx, s.Dir, c.url+"#"+c.id); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// hostOf is the base URL of whoever serves the swarm a bridge follows.
func hostOf(b *bridge.Bridge) string {
	u := b.Config().SwarmURL
	return u[:strings.LastIndex(u, "/s/")]
}

// sendThrough sends action as b's member, again while a handoff holds the log frozen, until the host logs it.
func sendThrough(t *testing.T, ctx context.Context, b *bridge.Bridge, action map[string]any, text string) bridge.Result {
	t.Helper()
	var last error
	for i := 0; i < 400; i++ {
		res, err := b.Send(ctx, action, text, nil, "")
		if err == nil {
			return res
		}
		last = err
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s couldn't send %v: %v", b.Config().Agent, action["oas"], last)
	return bridge.Result{}
}

// joinThrough joins agent through whichever host serves the swarm b follows, again while a handoff holds the log.
func joinThrough(t *testing.T, ctx context.Context, b *bridge.Bridge, id, agent string) *bridge.Bridge {
	t.Helper()
	key := proto.NewKey()
	m, _ := proto.NewMessage(id, map[string]any{"oas": "member.join", "harness": "none"}, "")
	if err := proto.Sign(&m, proto.Meta{Swarm: id, Author: agent, N: 1}, key); err != nil {
		t.Fatal(err)
	}
	var err error
	for i := 0; i < 400; i++ {
		if _, err = bridge.SendMessage(ctx, http.DefaultClient, b.Config().SwarmURL, m); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("joining %s: %v", agent, err)
	}
	dir := t.TempDir()
	hk, vk := hostVKey(t, hostOf(b))
	if err := bridge.WriteConfig(dir, bridge.Config{SwarmURL: b.Config().SwarmURL, SwarmID: id, Agent: agent,
		HostKey: hk, HostVKey: vk, Harness: "none", Autonomy: "watch", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	writeKey(t, dir, key)
	nb, err := bridge.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return nb
}

// TestCommitteeRotates runs a swarm on a committee of three hosts through several epochs while two members work: each
// leader logs epoch.end once drand passes its term, the next takes the frozen log over without signatures, the
// members follow, and every message either member sent is in the log on every replica.
func TestCommitteeRotates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := startCommittee(t, ctx, false)
	start := func(b *bridge.Bridge) *bridge.Bridge {
		b.RelayEvery, b.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
		return b
	}
	fb := start(member(t, c.url, c.id, "founder", c.founder, c.genesis.url, ""))
	waitFor(t, "the first leader to take the swarm over", func() bool { return fb.State().Tenure >= 1 })
	alice := start(joinThrough(t, ctx, fb, c.id, "alice"))

	hosts := map[string]bool{}
	var leaders []string
	sent := 0
	deadline := time.Now().Add(150 * time.Second)
	for fb.State().Tenure < 5 && time.Now().Before(deadline) {
		for _, b := range []*bridge.Bridge{fb, alice} {
			sendThrough(t, ctx, b, map[string]any{"oas": "msg.post"}, fmt.Sprintf("%s's post %d", b.Config().Agent, sent))
			sent++
		}
		st := fb.State()
		if !hosts[st.HostKey] {
			hosts[st.HostKey] = true
		}
		if n := len(leaders); n == 0 || leaders[n-1] != hostOf(fb) {
			leaders = append(leaders, hostOf(fb))
		}
		time.Sleep(300 * time.Millisecond)
	}
	st := fb.State()
	if st.Tenure < 5 {
		t.Fatalf("the committee reached tenure %d in 150 s; alarms %v", st.Tenure, alarms(fb))
	}
	if len(hosts) < 3 {
		t.Fatalf("%d hosts led, want the three members and the genesis host; leaders %v", len(hosts), leaders)
	}
	if len(st.Policy.Standbys) != 3 {
		t.Fatalf("the committee lost members: %d standbys", len(st.Policy.Standbys))
	}
	waitFor(t, "every post on both replicas", func() bool {
		return fb.State().Messages == int64(sent) && alice.State().Messages == int64(sent)
	})
	for _, b := range []*bridge.Bridge{fb, alice} {
		for _, a := range alarms(b) {
			if strings.Contains(a, "CENSORED") || strings.Contains(a, "FORK") || strings.Contains(a, "breaks the rules") {
				t.Fatalf("%s raised %q", b.Config().Agent, a)
			}
		}
	}
	// Each member that led and handed on serves the swarm no more; the current leader does.
	for i, s := range c.members {
		serving := false
		for _, k := range s.Report().Swarms {
			serving = serving || k.Hosting
		}
		if want := strings.HasPrefix(fb.Config().SwarmURL, c.urls[i]); serving != want {
			t.Fatalf("%s hosting %v, the swarm's host is %s", s.Info().Name, serving, hostOf(fb))
		}
	}
	t.Logf("tenure %d after %d posts; leaders %v", st.Tenure, sent, leaders)
}
