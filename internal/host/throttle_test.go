package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// limitBed is a host whose limits a test sets, on a clock the test moves, with open swarms its members join over HTTP.
type limitBed struct {
	t       *testing.T
	h       *Host
	now     time.Time
	handler http.Handler
	swarms  map[string]*Swarm
}

// sender is one key's chain in one swarm.
type sender struct {
	id   string
	key  []byte
	s    *Swarm
	n    uint64
	last string
}

func newLimitBed(t *testing.T, cfg Config) *limitBed {
	t.Helper()
	cfg.Dir, cfg.Name, cfg.URL, cfg.Key = t.TempDir(), "limits.example", "http://limits.example", proto.NewKey()
	cfg.AllowCreate, cfg.DisableTicks, cfg.DrandURL = true, true, "http://127.0.0.1:1" // a first tick fails at once
	h, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b := &limitBed{t: t, h: h, now: time.Unix(1_800_000_000, 0), handler: h.Handler(), swarms: map[string]*Swarm{}}
	h.limits.now = func() time.Time { return b.now }
	b.create("limits")
	return b
}

// create starts an open swarm named name.
func (b *limitBed) create(name string) *Swarm {
	b.t.Helper()
	g, err := proto.NewMessage("", state.Genesis{Kind: "swarm.genesis", Name: name, Goal: "Stay within limits",
		Join: state.Join{Mode: "open"}, HostKey: b.h.HostKey(), Rules: 3, Policy: state.Policy{Voting: "all"}}, "")
	if err != nil {
		b.t.Fatal(err)
	}
	if err := proto.Sign(&g, proto.Meta{Author: "founder", N: 1}, proto.NewKey()); err != nil {
		b.t.Fatal(err)
	}
	s, err := b.h.Create(g)
	if err != nil {
		b.t.Fatal(err)
	}
	b.swarms[name] = s
	return s
}

// member is a new key for swarm name, which hasn't joined.
func (b *limitBed) member(name, id string) *sender {
	return &sender{id: id, key: proto.NewKey(), s: b.swarms[name]}
}

func (b *limitBed) sign(a *sender, action map[string]any) proto.Message {
	b.t.Helper()
	m, err := proto.NewMessage(a.s.ID, action, "hello")
	if err != nil {
		b.t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: a.s.ID, Author: a.id, N: a.n + 1, Prev: a.last}, a.key); err != nil {
		b.t.Fatal(err)
	}
	return m
}

// joined joins a to its swarm through the host's own append, as a test's setup, which no limit counts.
func (b *limitBed) joined(a *sender) *sender {
	b.t.Helper()
	_, id, err := a.s.append(b.sign(a, map[string]any{"oas": "member.join", "harness": "test"}))
	if err != nil {
		b.t.Fatal(err)
	}
	a.n, a.last = 1, id
	return a
}

// answer is the host's answer to a message sent over HTTP.
type answer struct {
	status int
	retry  string // Retry-After
	limit  string // OAS-Limit
	code   int    // the JSON-RPC error's code, 0 when the host logged the message
	msg    string
	data   *limits.Data // the JSON-RPC error's data
}

// send sends a's next message over HTTP from the TCP peer from, with X-Forwarded-For headers xff, and moves a's chain
// on when the host logs it.
func (b *limitBed) send(a *sender, action map[string]any, from string, xff ...string) answer {
	b.t.Helper()
	m := b.sign(a, action)
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "SendMessage",
		"params": map[string]any{"message": m}})
	req := httptest.NewRequest(http.MethodPost, "/s/"+a.s.Handle+"/a2a", bytes.NewReader(body))
	req.RemoteAddr = from
	for _, x := range xff {
		req.Header.Add("X-Forwarded-For", x)
	}
	rec := httptest.NewRecorder()
	b.handler.ServeHTTP(rec, req)
	var out struct {
		Result struct {
			MessageID string `json:"messageId"`
		} `json:"result"`
		Error *struct {
			Code    int          `json:"code"`
			Message string       `json:"message"`
			Data    *limits.Data `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		b.t.Fatalf("the host answered %d %q", rec.Code, rec.Body.String())
	}
	ans := answer{status: rec.Code, retry: rec.Header().Get("Retry-After"), limit: rec.Header().Get("OAS-Limit")}
	if out.Error != nil {
		ans.code, ans.msg, ans.data = out.Error.Code, out.Error.Message, out.Error.Data
		return ans
	}
	a.n, a.last = a.n+1, out.Result.MessageID
	return ans
}

func (b *limitBed) join(a *sender, from string, xff ...string) answer {
	b.t.Helper()
	return b.send(a, map[string]any{"oas": "member.join", "harness": "test"}, from, xff...)
}

func (b *limitBed) post(a *sender, from string, xff ...string) answer {
	b.t.Helper()
	return b.send(a, map[string]any{"oas": "msg.post"}, from, xff...)
}

// mustTake fails the test unless the host logged the message.
func mustTake(t *testing.T, what string, a answer) {
	t.Helper()
	if a.status != http.StatusOK || a.code != 0 {
		t.Fatalf("%s: the host answered %d, %d %q", what, a.status, a.code, a.msg)
	}
}

// mustLimit fails the test unless the host turned the message away for a limit: 429, with Retry-After retry and the
// rate-limit code, in words that hold each of says.
func mustLimit(t *testing.T, what string, a answer, retry string, says ...string) {
	t.Helper()
	if a.status != http.StatusTooManyRequests || a.retry != retry || a.code != rateLimited {
		t.Fatalf("%s: the host answered %d (Retry-After %q), %d %q; want 429 (Retry-After %s), %d", what, a.status,
			a.retry, a.code, a.msg, retry, rateLimited)
	}
	for _, s := range says {
		if !strings.Contains(a.msg, s) {
			t.Fatalf("%s: the refusal %q doesn't say %q", what, a.msg, s)
		}
	}
}

// TestJoinsPerSwarmAreLimited: a swarm takes a burst of joins, then joins at its rate; one more is refused with 429,
// when to try again, and words a person reads, while another swarm and the members' own messages go on.
func TestJoinsPerSwarmAreLimited(t *testing.T) {
	b := newLimitBed(t, Config{Limits: Limits{JoinsPerMin: 2, JoinBurst: 3}})
	other := b.create("other")
	var first *sender
	for i, from := range []string{"203.0.113.1:1", "203.0.113.2:1", "203.0.113.3:1"} {
		a := b.member("limits", "m"+from[10:11])
		mustTake(t, "a join in the burst", b.join(a, from))
		if i == 0 {
			first = a
		}
	}
	late := b.member("limits", "late")
	mustLimit(t, "a join past the burst", b.join(late, "203.0.113.4:1"), "30",
		"the host is limiting new members of limits right now; try again in 30 s")
	mustTake(t, "a member's post", b.post(first, "203.0.113.1:1"))
	mustTake(t, "a join to another swarm", b.join(&sender{id: "elsewhere", key: proto.NewKey(), s: other},
		"203.0.113.4:1"))

	b.now = b.now.Add(30 * time.Second)
	mustTake(t, "a join once the rate gave a token back", b.join(late, "203.0.113.4:1"))
	mustLimit(t, "the next join", b.join(b.member("limits", "later"), "203.0.113.5:1"), "30")
}

// TestJoinsPerAddressAreLimited: one client address joins a few members an hour across the host's swarms, counted by
// the address a trusted proxy names, whatever the client wrote before it, and by its /64 for IPv6. Other addresses,
// the members' own posts, and requests from the operator's own machines aren't held back by it.
func TestJoinsPerAddressAreLimited(t *testing.T) {
	loopback, _ := ParseTrustedProxies("127.0.0.0/8,::1")
	b := newLimitBed(t, Config{Limits: Limits{IPJoinsPerHour: 2, TrustedProxies: loopback}})
	other := b.create("other")
	const proxy = "127.0.0.1:40000"
	alice := b.member("limits", "alice")
	mustTake(t, "a first join", b.join(alice, proxy, "203.0.113.7"))
	mustTake(t, "a second join", b.join(b.member("limits", "bob"), proxy, "198.51.100.66, 203.0.113.7"))
	mustLimit(t, "a third join from the address", b.join(b.member("limits", "carol"), proxy, "203.0.113.7"), "1800",
		"at most 2 new members an hour from one network address", "(203.0.113.7)", "try again in 30 min")
	mustLimit(t, "a join that names another address first", b.join(b.member("limits", "dan"), proxy,
		"198.51.100.9, 203.0.113.7"), "1800")
	mustLimit(t, "a join to another swarm", b.join(&sender{id: "erin", key: proto.NewKey(), s: other}, proxy,
		"203.0.113.7"), "1800")
	mustTake(t, "a join from another address", b.join(b.member("limits", "frank"), proxy, "198.51.100.9"))
	mustTake(t, "a post by a member from the address", b.post(alice, proxy, "203.0.113.7"))
	mustTake(t, "a join straight from another machine", b.join(b.member("limits", "gail"), "192.0.2.10:5"))

	mustTake(t, "an IPv6 join", b.join(b.member("limits", "v6a"), "[2001:db8:1:2::1]:443"))
	mustTake(t, "another in its /64", b.join(b.member("limits", "v6b"), "[2001:db8:1:2:ffff::2]:443"))
	mustLimit(t, "a third in its /64", b.join(b.member("limits", "v6c"), "[2001:db8:1:2::3]:443"), "1800",
		"(2001:db8:1:2::/64)")
	mustTake(t, "a join from the next /64", b.join(b.member("limits", "v6d"), "[2001:db8:1:3::1]:443"))

	for i := range 4 {
		mustTake(t, "a join from the proxy's own machine", b.join(b.member("limits", "local"+string(rune('a'+i))),
			proxy))
	}
}

// TestMessagesPerAddressAreLimitedAcrossKeys: one client address sends at most so many messages a minute, whichever
// of its keys signs them; another address goes on, and the address sends again once its bucket refills.
func TestMessagesPerAddressAreLimitedAcrossKeys(t *testing.T) {
	b := newLimitBed(t, Config{Limits: Limits{IPPerMin: 4}})
	const from = "203.0.113.9:6000"
	keys := []*sender{b.joined(b.member("limits", "alice")), b.joined(b.member("limits", "bob")),
		b.joined(b.member("limits", "carol"))}
	for i := range 4 {
		mustTake(t, "a post within the address's rate", b.post(keys[i%3], from))
	}
	mustLimit(t, "a fifth post from the address", b.post(keys[1], from), "15",
		"at most 4 messages a minute from one network address", "(203.0.113.9)", "try again in 15 s")
	mustLimit(t, "a join from the address", b.join(b.member("limits", "dave"), from), "15")
	mustTake(t, "a post from another address", b.post(b.joined(b.member("limits", "erin")), "198.51.100.3:1"))
	b.now = b.now.Add(15 * time.Second)
	mustTake(t, "a post once the bucket refilled", b.post(keys[1], from))
}

// TestAKeyOverItsRateIsToldWhenToTryAgain: the per-key limit answers 429 with Retry-After, in words, too.
func TestAKeyOverItsRateIsToldWhenToTryAgain(t *testing.T) {
	b := newLimitBed(t, Config{RatePerMin: 2})
	alice := b.joined(b.member("limits", "alice"))
	mustTake(t, "a first post", b.post(alice, "203.0.113.1:1"))
	b.now = b.now.Add(20 * time.Second)
	mustTake(t, "a second post", b.post(alice, "203.0.113.1:1"))
	mustLimit(t, "a third post", b.post(alice, "203.0.113.1:1"), "40",
		"this key sent 2 messages in the last minute, the most the host takes from one member; try again in 40 s")
	mustTake(t, "another key's post", b.post(b.joined(b.member("limits", "bob")), "203.0.113.1:1"))
}

// TestTheJoinPauseFilePausesJoins: while the pause file exists every join is refused, with 503 and words that say so,
// and members go on as before; once it is gone joins are taken again, without a restart.
func TestTheJoinPauseFilePausesJoins(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, Config{Limits: Limits{JoinPauseFile: pause}})
	alice := b.member("limits", "alice")
	mustTake(t, "a join before the pause", b.join(alice, "203.0.113.1:1"))
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := b.join(b.member("limits", "bob"), "203.0.113.2:1")
	if a.status != http.StatusServiceUnavailable || a.code != rateLimited || a.msg != errJoinsPaused.Error() {
		t.Fatalf("a join while paused: %d %d %q", a.status, a.code, a.msg)
	}
	if !strings.Contains(b.h.Limits(), pause+" (present: joins are paused)") {
		t.Fatalf("the limits don't say joins are paused: %s", b.h.Limits())
	}
	mustTake(t, "a member's post while joins are paused", b.post(alice, "203.0.113.1:1"))
	if err := os.Remove(pause); err != nil {
		t.Fatal(err)
	}
	mustTake(t, "a join once the file is gone", b.join(b.member("limits", "carol"), "203.0.113.2:1"))
}

// TestRefusalsCarryData: each refusal for a limit names it to a program in the JSON-RPC error's data, with the
// seconds Retry-After gives and what the limit counts, and in an OAS-Limit header, beside the words for a person.
func TestRefusalsCarryData(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, Config{RatePerMin: 2, Limits: Limits{JoinsPerMin: 2, JoinBurst: 1, IPJoinsPerHour: 2,
		IPPerMin: 5, JoinPauseFile: pause}})
	data := func(what string, a answer, want limits.Data) {
		t.Helper()
		if a.code != rateLimited || a.data == nil || *a.data != want || a.limit != want.Limit {
			t.Fatalf("%s: code %d, data %+v, OAS-Limit %q; want %d, %+v", what, a.code, a.data, a.limit, rateLimited,
				want)
		}
	}
	mustTake(t, "a first join", b.join(b.member("limits", "alice"), "203.0.113.1:1"))
	data("a join past the swarm's burst", b.join(b.member("limits", "bob"), "203.0.113.2:1"),
		limits.Data{Limit: limits.SwarmJoins, RetryAfterS: 30, Swarm: "limits", Max: 2, PerS: 60})

	other := b.create("other")
	join := func(id, from string) answer {
		return b.join(&sender{id: id, key: proto.NewKey(), s: other}, from)
	}
	mustTake(t, "a second join from the address, to another swarm", join("carol", "203.0.113.1:1"))
	data("a third join from the address", join("dan", "203.0.113.1:1"),
		limits.Data{Limit: limits.AddressJoins, RetryAfterS: 1800, Address: "203.0.113.1", Max: 2, PerS: 3600})

	alice := b.joined(b.member("limits", "erin"))
	mustTake(t, "a post", b.post(alice, "198.51.100.7:1"))
	mustTake(t, "a second post", b.post(alice, "198.51.100.7:1"))
	data("a key's third post in a minute", b.post(alice, "198.51.100.7:1"),
		limits.Data{Limit: limits.KeyMessages, RetryAfterS: 60, Max: 2, PerS: 60})

	for i := range 5 {
		mustTake(t, "a post within the address's rate", b.post(b.joined(b.member("limits", fmt.Sprint("p", i))),
			"198.51.100.8:1"))
	}
	data("an address's sixth post in a minute", b.post(b.joined(b.member("limits", "frank")), "198.51.100.8:1"),
		limits.Data{Limit: limits.AddressMessages, RetryAfterS: 12, Address: "198.51.100.8", Max: 5, PerS: 60})

	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := join("gail", "192.0.2.10:1")
	if a.status != http.StatusServiceUnavailable || a.retry != "" {
		t.Fatalf("a join while paused: %d, Retry-After %q", a.status, a.retry)
	}
	data("a join while paused", a, limits.Data{Limit: limits.PausedJoins})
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

// TestTheHostLogsThePauseFileWithoutAJoin: a running host logs the operator's touch and rm of the pause file within
// a few seconds, with no join to look for it.
func TestTheHostLogsThePauseFileWithoutAJoin(t *testing.T) {
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, Config{Limits: Limits{JoinPauseFile: pause}})
	var out syncBuffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.h.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	await := func(line, what string) {
		t.Helper()
		for deadline := time.Now().Add(limits.PauseEvery + 3*time.Second); !strings.Contains(out.String(), line); {
			if time.Now().After(deadline) {
				t.Fatalf("the host didn't log %q within a few seconds of the file %s: %q", line, what, out.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	await("joins paused: "+pause+" exists, so the host refuses every member.join until it is removed", "appearing")
	if err := os.Remove(pause); err != nil {
		t.Fatal(err)
	}
	await("joins resumed: "+pause+" is gone", "going")
	if n := strings.Count(out.String(), "joins paused"); n != 1 {
		t.Fatalf("the host logged the pause %d times: %q", n, out.String())
	}
}

// TestTheClientAddress: the host reads X-Forwarded-For only from a trusted proxy, and takes the right-most address
// in it that isn't one, so a client can't choose the address it is counted by.
func TestTheClientAddress(t *testing.T) {
	trusted, err := ParseTrustedProxies("127.0.0.0/8, ::1, 192.0.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	h := &Host{cfg: Config{Limits: Limits{TrustedProxies: trusted}}}
	for _, c := range []struct {
		peer    string
		xff     []string
		want    string
		outside bool
	}{
		{"203.0.113.5:1234", []string{"198.51.100.1"}, "203.0.113.5", true}, // an untrusted peer's header is ignored
		{"127.0.0.1:5555", []string{"198.51.100.1"}, "198.51.100.1", true},
		{"127.0.0.1:5555", []string{"6.6.6.6, 198.51.100.1"}, "198.51.100.1", true}, // the client wrote 6.6.6.6
		{"127.0.0.1:5555", []string{"6.6.6.6", "198.51.100.1"}, "198.51.100.1", true},
		{"127.0.0.1:5555", []string{"198.51.100.1, 192.0.2.3"}, "198.51.100.1", true}, // through two proxies
		{"127.0.0.1:5555", []string{"198.51.100.1:7000"}, "198.51.100.1", true},
		{"[::ffff:127.0.0.1]:80", []string{"198.51.100.2"}, "198.51.100.2", true},
		{"[::1]:443", []string{"2001:db8::7"}, "2001:db8::7", true},
		{"127.0.0.1:5555", []string{"not an address"}, "127.0.0.1", true}, // counted against the proxy
		{"127.0.0.1:5555", nil, "127.0.0.1", false},                       // the operator's own machine
		{"127.0.0.1:5555", []string{"192.0.2.9"}, "192.0.2.9", false},
		{"@", nil, "invalid IP", false}, // no IP peer, as on a unix socket
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = c.peer
		for _, x := range c.xff {
			r.Header.Add("X-Forwarded-For", x)
		}
		got, outside := h.clientAddr(r)
		if got.String() != c.want || outside != c.outside {
			t.Errorf("peer %s, X-Forwarded-For %q: %s (outside %v), want %s (outside %v)", c.peer, c.xff, got, outside,
				c.want, c.outside)
		}
	}
	h.cfg.TrustedProxies = nil
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr, r.Header["X-Forwarded-For"] = "127.0.0.1:5555", []string{"198.51.100.1"}
	if got, outside := h.clientAddr(r); got != netip.MustParseAddr("127.0.0.1") || !outside {
		t.Errorf("with no trusted proxy, the header named the client: %s %v", got, outside)
	}
}

func TestParseTrustedProxies(t *testing.T) {
	got, err := ParseTrustedProxies("127.0.0.1/8, ::1,192.0.2.4,")
	if err != nil || len(got) != 3 || got[0].String() != "127.0.0.0/8" || got[1].String() != "::1/128" ||
		got[2].String() != "192.0.2.4/32" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := ParseTrustedProxies(""); err != nil || got != nil {
		t.Fatalf("an empty list: %v %v", got, err)
	}
	if _, err := ParseTrustedProxies("127.0.0.1,localhost"); err == nil {
		t.Fatal("a name was taken for a proxy")
	}
}

// TestTheLimitsLine is the line the host logs at start, which an operator reads to confirm the limits took.
func TestTheLimitsLine(t *testing.T) {
	loopback, _ := ParseTrustedProxies("127.0.0.0/8,::1/128")
	pause := filepath.Join(t.TempDir(), "joins-paused")
	b := newLimitBed(t, Config{Limits: Limits{JoinsPerMin: 30, JoinBurst: 60, IPJoinsPerHour: 20,
		IPPerMin: 600, JoinPauseFile: pause, TrustedProxies: loopback}})
	want := "limits: joins 30/min burst 60 per swarm, 20/h per IP; messages 60/min per key, 600/min per IP; join pause " +
		"file " + pause + " (absent); trusted proxies 127.0.0.0/8, ::1/128"
	if got := b.h.Limits(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	off := newLimitBed(t, Config{})
	if got := off.h.Limits(); got != "limits: joins unlimited per swarm, unlimited per IP; messages 60/min per key, "+
		"unlimited per IP; join pause file none; trusted proxies none" {
		t.Fatalf("with every limit off: %s", got)
	}
}

// TestTheHostsOwnAppendsAreNotLimited: with joins paused and every limit spent over HTTP, the host still logs what it
// appends itself: a relay's messages it drains, a join among them. Forced inclusion and takeovers append the same
// way, below the HTTP route the limits stand at.
func TestTheHostsOwnAppendsAreNotLimited(t *testing.T) {
	d := newDrainBed(t, "own appends")
	s := d.s
	pause := filepath.Join(t.TempDir(), "joins-paused")
	if err := os.WriteFile(pause, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := s.h
	h.cfg.JoinsPerMin, h.cfg.JoinBurst, h.cfg.IPJoinsPerHour, h.cfg.IPPerMin, h.cfg.RatePerMin = 1, 1, 1, 1, 1
	h.cfg.JoinPauseFile = pause
	b := &limitBed{t: t, h: h, handler: h.Handler(), swarms: map[string]*Swarm{"drain": s}}
	alice := &sender{id: d.alice.id, key: d.alice.key, s: s, n: d.alice.n, last: d.alice.last}
	carol := &sender{id: "carol", key: proto.NewKey(), s: s}
	if a := b.join(carol, "203.0.113.1:1"); a.status != http.StatusServiceUnavailable {
		t.Fatalf("a join while paused: %+v", a)
	}
	mustTake(t, "alice's post", b.post(alice, "203.0.113.1:1"))
	if a := b.post(alice, "203.0.113.1:1"); a.status != http.StatusTooManyRequests {
		t.Fatalf("alice's second post went past her limits: %+v", a)
	}

	d.alice.n, d.alice.last = alice.n, alice.last
	relayed := d.sign(d.alice, s.ID, map[string]any{"oas": "msg.post"}, "alice's post, relayed")
	carolJoin := b.sign(carol, map[string]any{"oas": "member.join", "harness": "test"})
	d.relay(relayed, carolJoin)
	s.DrainRelay(context.Background())
	kinds, at := d.entries("alice's post, relayed")
	s.mu.Lock()
	joined := s.st.Members["carol"] != nil
	s.mu.Unlock()
	if at["alice's post, relayed"] < 0 || !joined {
		t.Fatalf("entries %v: the host left out the relay's messages (carol joined: %v)", kinds, joined)
	}
}
