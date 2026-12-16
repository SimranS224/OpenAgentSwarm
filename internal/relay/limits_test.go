package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// limitBed is a relay with limits a test sets, posted to over HTTP from addresses the test names, for one swarm on
// rules 1, whose posts need no membership proof.
type limitBed struct {
	t     *testing.T
	g     *rig
	r     *Relay
	h     http.Handler
	swarm string
}

func newLimitBed(t *testing.T, l limits.Limits) *limitBed {
	g := newRig(t, func(r *Relay) { r.Limits = l })
	r := g.open()
	return &limitBed{t: t, g: g, r: r, h: r.Handler(), swarm: swarmID(1)}
}

// answer is the relay's answer to a post.
type answer struct {
	status int
	retry  string // Retry-After
	body   string
}

// signed is a message of action for the bed's swarm, signed by a new key.
func (b *limitBed) signed(action map[string]any, text string) proto.Message {
	b.t.Helper()
	return b.signedBy(proto.NewKey(), action, text)
}

func (b *limitBed) signedBy(key ed25519.PrivateKey, action map[string]any, text string) proto.Message {
	b.t.Helper()
	m, err := proto.NewMessage(b.swarm, action, text)
	if err != nil {
		b.t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: b.swarm, Author: "a", N: 1}, key); err != nil {
		b.t.Fatal(err)
	}
	return m
}

func (b *limitBed) join() proto.Message {
	return b.signed(map[string]any{"oas": "member.join", "harness": "test"}, "")
}

func (b *limitBed) msg() proto.Message {
	return b.signed(map[string]any{"oas": "msg.post"}, "hello")
}

// send posts m with the swarm's genesis, as a bridge does, from the TCP peer from with X-Forwarded-For headers xff.
func (b *limitBed) send(m proto.Message, from string, xff ...string) answer {
	b.t.Helper()
	body, _ := json.Marshal(Submission{Message: m, Genesis: genesisOf(b.swarm)})
	req := httptest.NewRequest(http.MethodPost, "/relay/v1/"+b.swarm+"/messages", bytes.NewReader(body))
	req.RemoteAddr = from
	for _, x := range xff {
		req.Header.Add("X-Forwarded-For", x)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	return answer{status: rec.Code, retry: rec.Header().Get("Retry-After"), body: strings.TrimSpace(rec.Body.String())}
}

// mustTake fails the test unless the relay kept the post.
func mustTake(t *testing.T, what string, a answer) {
	t.Helper()
	if a.status != http.StatusOK {
		t.Fatalf("%s: the relay answered %d %q", what, a.status, a.body)
	}
}

// mustLimit fails the test unless the relay turned the post away for a limit: 429, with Retry-After retry, in words
// that hold each of says.
func mustLimit(t *testing.T, what string, a answer, retry string, says ...string) {
	t.Helper()
	if a.status != http.StatusTooManyRequests || a.retry != retry {
		t.Fatalf("%s: the relay answered %d (Retry-After %q) %q; want 429 (Retry-After %s)", what, a.status, a.retry,
			a.body, retry)
	}
	for _, s := range says {
		if !strings.Contains(a.body, s) {
			t.Fatalf("%s: the refusal %q doesn't say %q", what, a.body, s)
		}
	}
}

// TestRelayLimitsJoinsPerAddress: a member.join posted straight to the relay counts against its client address, across
// swarms, as one sent to a host does: past --ip-join-rate it is refused with 429, when to try again and words a person
// reads. Another address's join, and the address's other posts, go on.
func TestRelayLimitsJoinsPerAddress(t *testing.T) {
	b := newLimitBed(t, limits.Limits{IPJoinsPerHour: 2})
	const from = "203.0.113.7:4000"
	mustTake(t, "a first join", b.send(b.join(), from))
	mustTake(t, "a second join", b.send(b.join(), from))
	mustLimit(t, "a third join from the address", b.send(b.join(), from), "1800",
		"the relay takes at most 2 new members an hour from one network address, and yours (203.0.113.7) has reached "+
			"that; try again in 30 min")
	other := &limitBed{t: t, g: b.g, r: b.r, h: b.h, swarm: swarmID(2)}
	mustLimit(t, "a join to another swarm from the address", other.send(other.join(), from), "1800")
	mustTake(t, "a join from another address", b.send(b.join(), "198.51.100.9:4000"))
	mustTake(t, "a post from the address", b.send(b.msg(), from))
	if es, _ := b.r.Entries(b.swarm, 0, 10); len(es) != 4 {
		t.Fatalf("the mailbox holds %d entries, want the 4 posts the relay took", len(es))
	}
}

// TestRelayLimitsJoinsPerSwarm: a swarm takes a burst of joins posted to the relay, then joins at its rate, whichever
// addresses they come from; another swarm, and the swarm's other posts, go on.
func TestRelayLimitsJoinsPerSwarm(t *testing.T) {
	b := newLimitBed(t, limits.Limits{JoinsPerMin: 2, JoinBurst: 3})
	for i := range 3 {
		mustTake(t, "a join in the burst", b.send(b.join(), fmt.Sprintf("203.0.113.%d:1", i+1)))
	}
	mustLimit(t, "a join past the burst", b.send(b.join(), "203.0.113.4:1"), "30",
		"the relay is limiting new members of this swarm right now; try again in 30 s")
	mustTake(t, "a post to the swarm", b.send(b.msg(), "203.0.113.4:1"))
	other := &limitBed{t: t, g: b.g, r: b.r, h: b.h, swarm: swarmID(2)}
	mustTake(t, "a join to another swarm", other.send(other.join(), "203.0.113.4:1"))
}

// TestRelayLimitsPostsPerAddress: every post from one client address counts against --ip-rate, whichever key signs
// it, joins among them; another address goes on.
func TestRelayLimitsPostsPerAddress(t *testing.T) {
	b := newLimitBed(t, limits.Limits{IPPerMin: 4})
	const from = "203.0.113.9:6000"
	key := proto.NewKey()
	for i := range 4 {
		m := b.msg()
		if i%2 == 0 {
			m = b.signedBy(key, map[string]any{"oas": "msg.post"}, fmt.Sprint("from one key ", i))
		}
		mustTake(t, "a post within the address's rate", b.send(m, from))
	}
	mustLimit(t, "a fifth post from the address", b.send(b.msg(), from), "15",
		"the relay takes at most 4 messages a minute from one network address, and yours (203.0.113.9) has reached "+
			"that; try again in 15 s")
	mustLimit(t, "a join from the address", b.send(b.join(), from), "15")
	mustTake(t, "a post from another address", b.send(b.msg(), "198.51.100.3:1"))
	// IPv6 addresses count by their /64.
	mustTake(t, "an IPv6 post", b.send(b.msg(), "[2001:db8:1:2::1]:443"))
	for range 3 {
		mustTake(t, "another in its /64", b.send(b.msg(), "[2001:db8:1:2:ffff::2]:443"))
	}
	mustLimit(t, "a fifth in its /64", b.send(b.msg(), "[2001:db8:1:2::3]:443"), "15", "(2001:db8:1:2::/64)")
}

// syncBuffer is a log's output a test reads while the log writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestTheRelayLogsThePauseFileWithoutAJoin: a relay watching its pause file logs the operator's touch and rm within a
// few seconds, with no join posted, and takes a file there at start as where it stands, not as a change.
func TestTheRelayLogsThePauseFileWithoutAJoin(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	b := newLimitBed(t, limits.Limits{JoinPauseFile: pause})
	var out syncBuffer
	b.r.log = log.New(&out, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.r.WatchPause(ctx)
	await := func(line, what string) {
		t.Helper()
		for deadline := time.Now().Add(limits.PauseEvery + 3*time.Second); !strings.Contains(out.String(), line); {
			if time.Now().After(deadline) {
				t.Fatalf("the relay didn't log %q within a few seconds of the file %s: %q", line, what, out.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := os.Remove(pause); err != nil {
		t.Fatal(err)
	}
	await("joins resumed: "+pause+" is gone", "going")
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	await("joins paused: "+pause+" exists, so the relay refuses every member.join until it is removed", "appearing")
	if got := strings.Count(out.String(), "joins "); got != 2 {
		t.Fatalf("the relay logged %d changes, want 2: %q", got, out.String())
	}
}

// TestRelayJoinPause: while the pause file exists the relay refuses every join posted to it with 503 and words that
// say so, without a restart, and takes every other post; once the file is gone it takes joins again. A join it
// already holds still gets its entry back.
func TestRelayJoinPause(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, limits.Limits{JoinPauseFile: pause})
	held := b.join()
	mustTake(t, "a join before the pause", b.send(held, "203.0.113.1:1"))
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := b.send(b.join(), "203.0.113.2:1")
	if a.status != http.StatusServiceUnavailable || a.body != limits.JoinsPaused("relay") {
		t.Fatalf("a join while paused: %d %q", a.status, a.body)
	}
	if !strings.Contains(a.body, "its operator has paused joins") {
		t.Fatalf("the refusal doesn't say joins are paused: %q", a.body)
	}
	if line := b.r.Limits.Line(RatePerMinute); !strings.Contains(line, pause+" (present: joins are paused)") {
		t.Fatalf("the limits line doesn't say joins are paused: %s", line)
	}
	mustTake(t, "a post while joins are paused", b.send(b.msg(), "203.0.113.2:1"))
	mustTake(t, "a join the relay holds, posted again", b.send(held, "203.0.113.1:1"))
	if err := os.Remove(pause); err != nil {
		t.Fatal(err)
	}
	mustTake(t, "a join once the file is gone", b.send(b.join(), "203.0.113.2:1"))
}

// TestRelayReadsTheClientAddressAsAHostDoes: the relay reads X-Forwarded-For only from a trusted proxy, and takes the
// right-most address in it that isn't one, so a client that writes its own header is still counted by its own
// address; a request whose every hop is a trusted proxy's, the operator's own, isn't counted.
func TestRelayReadsTheClientAddressAsAHostDoes(t *testing.T) {
	loopback, _ := limits.ParseTrustedProxies("127.0.0.0/8,::1")
	b := newLimitBed(t, limits.Limits{IPPerMin: 2, TrustedProxies: loopback})
	const spoofer = "203.0.113.5:1234"
	mustTake(t, "a first post", b.send(b.msg(), spoofer, "198.51.100.1"))
	mustTake(t, "a second post", b.send(b.msg(), spoofer, "198.51.100.2"))
	mustLimit(t, "a third post naming yet another address", b.send(b.msg(), spoofer, "198.51.100.3"), "30",
		"(203.0.113.5)")

	const proxy = "127.0.0.1:40000"
	mustTake(t, "a post through the proxy", b.send(b.msg(), proxy, "192.0.2.7"))
	mustTake(t, "one that names another address first", b.send(b.msg(), proxy, "198.51.100.9, 192.0.2.7"))
	mustLimit(t, "a third from the address the proxy names", b.send(b.msg(), proxy, "198.51.100.10", "192.0.2.7"),
		"30", "(192.0.2.7)")
	mustTake(t, "a post from another address through the proxy", b.send(b.msg(), proxy, "192.0.2.8"))
	for range 4 {
		mustTake(t, "a post from the proxy's own machine", b.send(b.msg(), proxy))
	}
}

// TestRelayKeepsExitsPastItsAddressLimits: with joins paused and every limit on the address and the swarm spent, the
// relay still takes the posts it keeps past its mailbox's limits (pastLimits), a member's exit notice and exit
// signature, so a busy address can't keep a swarm from leaving its host; anything else is refused. Reads are never
// limited.
func TestRelayKeepsExitsPastItsAddressLimits(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, limits.Limits{JoinsPerMin: 1, JoinBurst: 1, IPJoinsPerHour: 1, IPPerMin: 2,
		JoinPauseFile: pause})
	const from = "203.0.113.20:1"
	mustTake(t, "a join", b.send(b.join(), from))
	mustTake(t, "a post", b.send(b.msg(), from))
	mustLimit(t, "a post past the address's rate", b.send(b.msg(), from), "30")
	if a := b.send(b.join(), "198.51.100.20:1"); a.status != http.StatusTooManyRequests {
		t.Fatalf("a join past the swarm's rate: %d %q", a.status, a.body)
	}
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	notice := b.signed(map[string]any{"oas": "host.failure", "statement": map[string]any{"swarm": b.swarm,
		"tenure": 1, "base_size": 2, "base_root": "AAAA"}}, "the host is down")
	mustTake(t, "an exit notice from the spent address", b.send(notice, from))
	sign := b.signed(map[string]any{"oas": "exit.sign", "swarm": b.swarm, "tenure": 1, "base_size": 2,
		"base_root": "AAAA"}, "")
	mustTake(t, "an exit signature from the spent address", b.send(sign, from))
	mustLimit(t, "a post that isn't an exit", b.send(b.msg(), from), "30")
	if a := b.send(b.join(), from); a.status != http.StatusServiceUnavailable {
		t.Fatalf("a join while paused: %d %q", a.status, a.body)
	}

	req := httptest.NewRequest(http.MethodGet, "/relay/v1/"+b.swarm+"/messages?from=0", nil)
	req.RemoteAddr = from
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	var es []Entry
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &es) != nil || len(es) != 4 {
		t.Fatalf("a read from the spent address: %d, %d entries", rec.Code, len(es))
	}
}

// TestRelayLimitsOffByDefault: a relay given no limits takes every post, as before; so does Submit, which no HTTP
// request reaches and so no address names.
func TestRelayLimitsOffByDefault(t *testing.T) {
	b := newLimitBed(t, limits.Limits{})
	for range 30 {
		mustTake(t, "a join", b.send(b.join(), "203.0.113.30:1"))
	}
	b.r.Limits = limits.Limits{IPPerMin: 1, IPJoinsPerHour: 1, JoinsPerMin: 1, JoinBurst: 1,
		JoinPauseFile: filepath.Join(t.TempDir(), "absent")}
	if err := os.WriteFile(b.r.Limits.JoinPauseFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := submit(b.r, b.swarm, b.join()); err != nil {
			t.Fatalf("a join submitted in process: %v", err)
		}
	}
}
