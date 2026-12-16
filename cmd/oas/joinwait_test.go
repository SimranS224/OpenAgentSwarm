package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
)

// keepJoinSleep has oas join wait with sleep for the rest of the test.
func keepJoinSleep(t *testing.T, sleep func(time.Duration) bool) {
	prev := joinSleep
	joinSleep = sleep
	t.Cleanup(func() { joinSleep = prev })
}

// joinHome is a fresh home for a test's joins, with no managed settings.
func joinHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OAS_HOME", "")
	managedSettings(t, "")
	return home
}

// TestJoinWaitsForAPlace: a join the host turns away because the swarm is taking new members as fast as it allows
// waits, says so on one line, and tries again by itself until it gets in, under the name and folders its one consent
// screen showed, with nothing of a refused try on disk while it waits.
func TestJoinWaitsForAPlace(t *testing.T) {
	home := joinHome(t)
	url, h := testHostWith(t, host.Config{Limits: host.Limits{JoinsPerMin: 30, JoinBurst: 1}})
	link := testSwarmOn(t, url, h, "otters")
	if _, err := captureStdout(t, func() error {
		return runJoin([]string{link, "--yes", "--no-start", "--harness", "none", "--agent", "amber", "--workspace",
			filepath.Join(home, "ws-amber")})
	}); err != nil {
		t.Fatal(err)
	}
	members := filepath.Join(bridge.Home(), "swarms", "otters")
	var waits []time.Duration
	keepJoinSleep(t, func(d time.Duration) bool {
		if names, _ := os.ReadDir(members); len(names) != 1 {
			t.Errorf("while it waits, the swarm's folder holds %d memberships, want amber's alone", len(names))
		}
		if _, err := os.Stat(filepath.Join(home, "swarms")); err == nil {
			t.Error("while it waits, a refused try's workspace is on disk")
		}
		waits = append(waits, d)
		time.Sleep(2100 * time.Millisecond) // the swarm's next place, at 30 joins a minute
		return true
	})
	out, err := captureStdout(t, func() error {
		return runJoin([]string{link, "--yes", "--no-start", "--harness", "none"})
	})
	if err != nil {
		t.Fatalf("a join that waits for a place: %v\n%s", err, out)
	}
	if len(waits) == 0 {
		t.Fatalf("the join got in without waiting, so this test didn't try a refusal:\n%s", out)
	}
	for _, d := range waits {
		if d < joinWaitAtLeast || d > 2*joinWaitAtLeast {
			t.Fatalf("waited %s after a hint of 2 s, want %s to %s", d, joinWaitAtLeast, 2*joinWaitAtLeast)
		}
	}
	if n := strings.Count(out, "╭─ Join otters"); n != 1 {
		t.Fatalf("the consent screen showed %d times:\n%s", n, out)
	}
	if !regexp.MustCompile(`(?m)^otters is taking new members as fast as its host allows; waiting for a place \(try 2 ` +
		`in about \d+ s\)… Ctrl-C to stop$`).MatchString(out) {
		t.Fatalf("no line says the join waits for a place:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^Got a place in otters on try \d+, after about \d+ s\.$`).MatchString(out) {
		t.Fatalf("no line says the join got a place:\n%s", out)
	}
	agent := regexp.MustCompile(`make an agent key for (\S+),`).FindStringSubmatch(out)
	if agent == nil || !strings.Contains(out, "Joined otters as "+agent[1]+" ") {
		t.Fatalf("the join didn't keep the name its consent screen showed:\n%s", out)
	}
	if names, _ := os.ReadDir(members); len(names) != 2 {
		t.Fatalf("the swarm's folder holds %d memberships, want amber's and %s's", len(names), agent[1])
	}
}

// TestJoinFromAFullAddressSaysWhyAtOnce: a join from an address that has had this hour's new members is told whom the
// limit counts and when to come back, at once rather than after a long wait, and leaves nothing behind.
func TestJoinFromAFullAddressSaysWhyAtOnce(t *testing.T) {
	home := joinHome(t)
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	url, h := testHostBehind(t, host.Config{Limits: host.Limits{IPJoinsPerHour: 2, TrustedProxies: loopback}},
		func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Set("X-Forwarded-For", "203.0.113.10") // as the proxy in front of the host writes it
				next.ServeHTTP(w, r)
			})
		})
	link := testSwarmOn(t, url, h, "otters")
	keepJoinSleep(t, func(time.Duration) bool { t.Fatal("waited out an hour's limit"); return false })
	join := func(agent string) error {
		_, err := captureStdout(t, func() error {
			return runJoin([]string{link, "--yes", "--no-start", "--harness", "none", "--agent", agent,
				"--workspace", filepath.Join(home, "ws-"+agent)})
		})
		return err
	}
	for _, agent := range []string{"amber", "coral"} {
		if err := join(agent); err != nil {
			t.Fatal(err)
		}
	}
	err := join("dawn")
	re := regexp.MustCompile(`^this host takes at most 2 new members an hour from one network address, and yours ` +
		`\(203\.0\.113\.10\) has reached that\. Everyone on your network shares this limit: an office, campus or VPN ` +
		`counts as one address\. Try again in about (\d+) min, or from another network\.$`)
	m := re.FindStringSubmatch(fmt.Sprint(err))
	if m == nil {
		t.Fatalf("a join from a full address: %v", err)
	}
	if n, _ := strconv.Atoi(m[1]); n < 30 || n > 45 {
		t.Fatalf("told to come back in %d min, want 30 (the host's hint) to 45", n)
	}
	if _, err := os.Stat(membershipDir("otters", "dawn")); err == nil {
		t.Fatal("a refused join left its membership folder")
	}
}

// TestJoinOfAnOlderHostSaysWhatItSays: a host from before refusals carried data is answered as before: its words, at
// once, with no wait and nothing left behind.
func TestJoinOfAnOlderHostSaysWhatItSays(t *testing.T) {
	home := joinHome(t)
	const said = "the host is limiting new members of otters right now; try again in 1 s"
	url, h := testHostBehind(t, host.Config{}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/a2a") {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32005,"message":%q}}`, said)
		})
	})
	link := testSwarmOn(t, url, h, "otters")
	keepJoinSleep(t, func(time.Duration) bool { t.Fatal("waited on a refusal that carries no data"); return false })
	_, err := captureStdout(t, func() error {
		return runJoin([]string{link, "--yes", "--no-start", "--harness", "none", "--agent", "amber", "--workspace",
			filepath.Join(home, "ws-amber")})
	})
	if err == nil || err.Error() != "refused: "+said {
		t.Fatalf("a join an older host refused: %v", err)
	}
	if _, err := os.Stat(membershipDir("otters", "amber")); err == nil {
		t.Fatal("a refused join left its membership folder")
	}
}

// refusal is a host's refusal for the limit d names.
func refusal(d limits.Data) error {
	return fmt.Errorf("sending: %w", &bridge.HostRefusal{Code: limits.RateLimited, Message: "words", Data: &d})
}

// TestTheJoinWaiter: which refusals oas join waits out and for how long, what it says while it does, and when it stops.
func TestTheJoinWaiter(t *testing.T) {
	var out bytes.Buffer
	j := &joinWaiter{w: &out, swarm: "otters"}
	wait, err := j.next(refusal(limits.Data{Limit: limits.SwarmJoins, RetryAfterS: 1, Swarm: "otters", Max: 30,
		PerS: 60}))
	if err != nil || wait < joinWaitAtLeast || wait > 2*joinWaitAtLeast {
		t.Fatalf("after a swarm's limit hinting 1 s: %s, %v; want %s to %s", wait, err, joinWaitAtLeast,
			2*joinWaitAtLeast)
	}
	want := fmt.Sprintf("otters is taking new members as fast as its host allows; waiting for a place (try 2 in about "+
		"%s)… Ctrl-C to stop\n", about(wait))
	if out.String() != want {
		t.Fatalf("said %q, want %q", out.String(), want)
	}

	out.Reset()
	j = &joinWaiter{w: &out, swarm: "otters"}
	near := limits.Data{Limit: limits.AddressJoins, RetryAfterS: 95, Address: "203.0.113.10", Max: 20, PerS: 3600}
	if wait, err = j.next(refusal(near)); err != nil || wait < 95*time.Second || wait > 190*time.Second {
		t.Fatalf("after an address's limit hinting 95 s: %s, %v; want 95 s to 190 s", wait, err)
	}
	want = fmt.Sprintf("this host takes at most 20 new members an hour from one network address, and yours "+
		"(203.0.113.10), which everyone on your network shares, has reached that; waiting for a place (try 2 in about "+
		"%s)… Ctrl-C to stop\n", about(wait))
	if out.String() != want {
		t.Fatalf("said %q, want %q", out.String(), want)
	}

	out.Reset()
	j = &joinWaiter{w: &out, swarm: "otters"}
	one := limits.Data{Limit: limits.AddressJoins, RetryAfterS: 95, Address: "203.0.113.10", Max: 1, PerS: 3600}
	if wait, err = j.next(refusal(one)); err != nil || wait < 95*time.Second || wait > 190*time.Second {
		t.Fatalf("after an address's limit of 1 hinting 95 s: %s, %v; want 95 s to 190 s", wait, err)
	}
	want = fmt.Sprintf("this host takes at most 1 new member an hour from one network address, and yours "+
		"(203.0.113.10), which everyone on your network shares, has reached that; waiting for a place (try 2 in about "+
		"%s)… Ctrl-C to stop\n", about(wait))
	if out.String() != want {
		t.Fatalf("said %q, want %q", out.String(), want)
	}

	far := near
	far.RetryAfterS = 180
	backs := map[string]bool{}
	for range 200 {
		_, err := (&joinWaiter{w: io.Discard, swarm: "otters"}).next(refusal(far))
		m := regexp.MustCompile(`^this host takes at most 20 new members an hour from one network address, and yours ` +
			`\(203\.0\.113\.10\) has reached that\. Everyone on your network shares this limit: an office, campus or ` +
			`VPN counts as one address\. Try again in about (\d) min, or from another network\.$`).FindStringSubmatch(
			fmt.Sprint(err))
		if m == nil || m[1] < "3" || m[1] > "5" {
			t.Fatalf("after an address's limit hinting 3 min: %v; want to come back in 3 to 5 min", err)
		}
		backs[m[1]] = true
	}
	if len(backs) < 2 {
		t.Fatalf("everyone told to come back in the same %v min", backs)
	}

	one.RetryAfterS = 180
	_, err = (&joinWaiter{w: io.Discard, swarm: "otters"}).next(refusal(one))
	if !strings.HasPrefix(fmt.Sprint(err), "this host takes at most 1 new member an hour from one network address") {
		t.Fatalf("a full address with a limit of 1: %v", err)
	}

	for _, d := range []limits.Data{{Limit: limits.PausedJoins}, {Limit: limits.AddressMessages, RetryAfterS: 1}} {
		err := refusal(d)
		if _, got := (&joinWaiter{w: io.Discard}).next(err); got != err {
			t.Fatalf("a refusal for %s: %v, want it as it came", d.Limit, got)
		}
	}
	plain := &bridge.HostRefusal{Code: limits.RateLimited, Message: "the host is limiting new members of otters right " +
		"now; try again in 1 s"}
	if _, got := (&joinWaiter{w: io.Discard}).next(plain); got != error(plain) {
		t.Fatalf("a refusal with no data: %v, want it as it came", got)
	}
}

// TestTheJoinWaiterShowsOneLine: on a terminal the wait is one line rewritten in place, ended with where the join got;
// off one, a line at the first refusal and then one a minute; and past joinWaitFor it gives up.
func TestTheJoinWaiterShowsOneLine(t *testing.T) {
	swarmFull := refusal(limits.Data{Limit: limits.SwarmJoins, RetryAfterS: 1, Swarm: "otters", Max: 30, PerS: 60})
	var out bytes.Buffer
	j := &joinWaiter{w: &out, swarm: "otters", inPlace: true, width: 200}
	for range 3 {
		if _, err := j.next(swarmFull); err != nil {
			t.Fatal(err)
		}
	}
	j.got()
	lines := strings.Split(out.String(), "\r\033[K")
	if len(lines) != 5 || lines[0] != "" || !strings.HasPrefix(lines[3], "otters is taking new members as fast as "+
		"its host allows; waiting for a place (try 4 in about") || strings.Contains(strings.Join(lines[:4], ""), "\n") ||
		!regexp.MustCompile(`^Got a place in otters on try 4, after about \d+ s\.\n$`).MatchString(lines[4]) {
		t.Fatalf("in place: %q", out.String())
	}

	out.Reset()
	j = &joinWaiter{w: &out, swarm: "otters", inPlace: true, width: 80} // the line doesn't fit: plain lines
	for range 30 {
		if _, err := j.next(swarmFull); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(out.String(), "\n"); n < 2 || n > 6 || strings.Contains(out.String(), "\r") {
		t.Fatalf("30 tries of 5 to 10 s, off a terminal the line fits on, printed %d lines, want one a minute: %q", n,
			out.String())
	}

	for {
		if _, err := j.next(swarmFull); err != nil {
			want := fmt.Sprintf("gave up after waiting 15 min for a place: otters was still taking new members as fast "+
				"as its host allows, and %d tries found none. Nothing was saved; run the same oas join again later.",
				j.tries)
			if err.Error() != want || j.waited != joinWaitFor {
				t.Fatalf("past the wait: %v (waited %s), want %q", err, j.waited, want)
			}
			break
		}
	}
}
