package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/relay"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// pausedSwarm is a rules-3 swarm whose policy names a relay, on a host that ticks and drains the relay, with joins
// paused at the host once its two members, the founder and alice, have joined. Alice reaches the host through a censor.
// The relay sits behind a proxy on its machine that names every client 203.0.113.50, as one in front of a public relay
// would name members behind one NAT.
type pausedSwarm struct {
	rl                    *relay.Relay
	relayURL, url, id     string
	fb, alice             *bridge.Bridge
	cut                   *atomic.Bool
	hostPause, relayPause string
}

// startPausedSwarm starts it with the relay run under relayLimits, trusting the proxy on loopback. When relayLimits
// names a pause file, the relay's is joins-paused in its folder, and it exists from the start too.
func startPausedSwarm(t *testing.T, ctx context.Context, relayLimits limits.Limits) *pausedSwarm {
	t.Helper()
	drandURL := fakeDrand(t)
	hostDir := t.TempDir()
	p := &pausedSwarm{hostPause: filepath.Join(hostDir, "joins-paused")}
	r := startHostConfig(t, host.Config{Dir: hostDir, Name: "test-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 200 * time.Millisecond, Limits: host.Limits{JoinPauseFile: p.hostPause}})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	relayDir := t.TempDir()
	rl, err := relay.Open(relayDir, "relay-1", drandURL)
	if err != nil {
		t.Fatal(err)
	}
	if relayLimits.JoinPauseFile != "" {
		relayLimits.JoinPauseFile = filepath.Join(relayDir, "joins-paused")
		p.relayPause = relayLimits.JoinPauseFile
	}
	relayLimits.TrustedProxies, _ = limits.ParseTrustedProxies("127.0.0.0/8,::1")
	rl.Limits = relayLimits
	h := rl.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Header.Set("X-Forwarded-For", "203.0.113.50")
		h.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	p.rl, p.relayURL = rl, srv.URL
	founder := proto.NewKey()
	p.url, p.id = createSwarmRules(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000,
		Relay: &state.Relay{Name: rl.Name(), URL: srv.URL, VKey: rl.VKey()}}, 3)
	var cutURL string
	p.cut, cutURL = censor(t, r.url)
	p.fb = member(t, p.url, p.id, "founder", founder, r.url, "")
	p.alice = joined(t, ctx, cutURL+"/s/integrity", p.id, "alice", r.url, t.TempDir())
	for _, b := range []*bridge.Bridge{p.fb, p.alice} {
		b.RelayEvery, b.RelayAfter = 300*time.Millisecond, 3*time.Second
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
	}
	for _, f := range []string{p.hostPause, p.relayPause} {
		if f != "" {
			if err := os.WriteFile(f, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return p
}

// strangerJoin is a member.join of a key no one has seen, as anyone may sign.
func (p *pausedSwarm) strangerJoin(t *testing.T, agent string) proto.Message {
	t.Helper()
	return p.stranger(t, agent, map[string]any{"oas": "member.join", "harness": "none"})
}

func (p *pausedSwarm) stranger(t *testing.T, agent string, action map[string]any) proto.Message {
	t.Helper()
	m, err := proto.NewMessage(p.id, action, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: p.id, Author: agent, N: 1}, proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	return m
}

// postToRelay posts m straight to the relay with the swarm's genesis, as anyone can, and returns the answer.
func (p *pausedSwarm) postToRelay(t *testing.T, m proto.Message) (int, string) {
	t.Helper()
	body, _ := json.Marshal(relay.Submission{Message: m, Genesis: swarmGenesis(t, p.url)})
	resp, err := http.Post(p.relayURL+"/relay/v1/"+p.id+"/messages", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(out))
}

// member waits for agent to be a member in the founder's replica, of the host's log, and says whether it became one.
func (p *pausedSwarm) member(agent string, within time.Duration) bool {
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if p.fb.State().Members[agent] != nil {
			return true
		}
	}
	return false
}

// quiet fails the test if any member's bridge holds an alarm or an omission.
func (p *pausedSwarm) quiet(t *testing.T) {
	t.Helper()
	for _, b := range []*bridge.Bridge{p.fb, p.alice} {
		if a, o := alarms(b), b.Omissions(); len(a) != 0 || len(o) != 0 {
			t.Fatalf("%s's bridge raised alarms %q, omissions %v", b.Config().Agent, a, o)
		}
	}
}

// TestARelayWithoutLimitsLetsAJoinPastAPausedHost is how things stood before relays had limits: joins paused at the
// host, a stranger posts a join straight to the swarm's relay, which takes any key's post on rules 3, and the host
// logs it from the relay, past its pause file, as it must log what it drains, or look a censor.
func TestARelayWithoutLimitsLetsAJoinPastAPausedHost(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := startPausedSwarm(t, ctx, limits.Limits{})
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, p.url, p.strangerJoin(t, "walter")); err == nil ||
		!strings.Contains(err.Error(), "its operator has paused joins") {
		t.Fatalf("a join sent to the paused host: %v", err)
	}
	if code, body := p.postToRelay(t, p.strangerJoin(t, "mallory")); code != http.StatusOK {
		t.Fatalf("the relay without limits refused the join: %d %s", code, body)
	}
	if !p.member("mallory", 15*time.Second) {
		t.Fatal("the host didn't log the join the relay held")
	}
	p.quiet(t)
}

// TestARelayHoldsJoinsToItsPause: the same swarm, its relay run with a host's default limits and its joins paused too.
// The stranger's join posted straight to the relay is refused there, never reaches the host's log, and no member raises
// an alarm; and the relay still carries the message of alice, whose messages the host refuses, to the log.
func TestARelayHoldsJoinsToItsPause(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := startPausedSwarm(t, ctx, limits.Limits{JoinsPerMin: 30, JoinBurst: 60, IPJoinsPerHour: 20, IPPerMin: 600,
		JoinPauseFile: "joins-paused"})
	code, body := p.postToRelay(t, p.strangerJoin(t, "mallory"))
	if code != http.StatusServiceUnavailable || body != limits.JoinsPaused("relay") {
		t.Fatalf("the stranger's join posted to the paused relay: %d %s", code, body)
	}
	p.relayed(t, ctx, "relayed past a censor")

	// A few drains later: the join never reached the relay's mailbox nor the host's log, and no one holds anything
	// against the host or the relay.
	p.ticks(5)
	if p.member("mallory", time.Second) {
		t.Fatal("the host logged the join the relay refused")
	}
	es, err := p.rl.Entries(p.id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		var m proto.Message
		json.Unmarshal(e.Message, &m)
		if a, _ := m.Action(); a.Kind == "member.join" {
			t.Fatalf("the relay holds a join, entry %d", e.Index)
		}
	}
	p.quiet(t)
}

// TestARelaysRefusalOfAMemberIsNoAlarm: a relay that takes one post a minute from an address carries the first message
// of alice's that the host refuses to the log, and refuses her next with 429. She is told why and when to try again,
// and no member counts the refusal against the host or the relay.
func TestARelaysRefusalOfAMemberIsNoAlarm(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := startPausedSwarm(t, ctx, limits.Limits{IPPerMin: 1})
	p.relayed(t, ctx, "the address's one post a minute")
	_, err := p.alice.Send(ctx, map[string]any{"oas": "msg.post"}, "one too many", nil, "")
	if err == nil || !strings.Contains(err.Error(), "the relay didn't take it either: 429 Too Many Requests the relay "+
		"takes at most 1 message a minute from one network address, and yours (203.0.113.50) has reached that; try "+
		"again in") {
		t.Fatalf("alice's message the relay refused for her address: %v", err)
	}
	t.Logf("alice is told: %v", err)
	p.ticks(5)
	p.quiet(t)
}

// relayed has alice send text while the censor refuses it at the host, and waits for the host to log it from the relay.
func (p *pausedSwarm) relayed(t *testing.T, ctx context.Context, text string) {
	t.Helper()
	p.cut.Store(true)
	if _, err := p.alice.Send(ctx, map[string]any{"oas": "msg.post"}, text, nil, ""); err == nil ||
		!strings.Contains(err.Error(), "It is on the relay as entry") {
		t.Fatalf("alice's message the host refused should go to the relay: %v", err)
	}
	for i := 0; i < 300; i++ {
		for _, it := range p.fb.Messages("", 10) {
			if it.From == "alice" && it.Text == text {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the host didn't log alice's message %q from the relay", text)
}

// ticks waits for the founder's replica to take n more entries, the host's ticks among them: as many drains of the
// relay.
func (p *pausedSwarm) ticks(n int64) {
	at := p.fb.State().Entries
	for i := 0; i < 200 && p.fb.State().Entries < at+n; i++ {
		time.Sleep(50 * time.Millisecond)
	}
}
