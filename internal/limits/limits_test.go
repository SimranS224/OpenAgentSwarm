package limits

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestABurstOfZeroIsTheRate: --join-burst 0 means a burst as large as --join-rate, in the buckets and in the line.
func TestABurstOfZeroIsTheRate(t *testing.T) {
	l := Limits{JoinsPerMin: 3}
	if !strings.Contains(l.Line(60), "joins 3/min burst 3 per swarm") {
		t.Fatalf("the line: %s", l.Line(60))
	}
	var b Buckets
	now := time.Unix(1_800_000_000, 0)
	wants := l.Wants("relay", "s", "this swarm", netip.Addr{}, false, true)
	for i := range 3 {
		if rf := b.Admit(now, wants, func(string) {}); rf != nil {
			t.Fatalf("join %d in the burst: %v", i, rf)
		}
	}
	if rf := b.Admit(now, wants, func(string) {}); rf == nil || rf.Status != 429 || rf.Wait != 20*time.Second {
		t.Fatalf("a join past the burst: %+v", rf)
	}
}

// TestSentencesCountOneAsASingular: a limit of 1 reads "1 message", not "1 messages", in every sentence that names
// a count, and a limit of 2 still reads "2 messages".
func TestSentencesCountOneAsASingular(t *testing.T) {
	addr := netip.MustParseAddr("203.0.113.10")
	sentences := func(l Limits) string {
		var all []string
		for _, w := range l.Wants("host", "s", "this swarm", addr, true, true) {
			all = append(all, w.Say, w.Note)
		}
		return strings.Join(all, "\n")
	}

	one := sentences(Limits{JoinsPerMin: 1, IPJoinsPerHour: 1, IPPerMin: 1})
	for _, want := range []string{"at most 1 message a minute", "at most 1 new member an hour",
		"past 1 message a minute", "past 1 join an hour", "past 1 join a minute"} {
		if !strings.Contains(one, want) {
			t.Fatalf("a limit of 1: missing %q in:\n%s", want, one)
		}
	}
	for _, wrong := range []string{"1 messages", "1 new members", "1 joins"} {
		if strings.Contains(one, wrong) {
			t.Fatalf("a limit of 1 reads as a plural (%q):\n%s", wrong, one)
		}
	}

	two := sentences(Limits{JoinsPerMin: 2, IPJoinsPerHour: 2, IPPerMin: 2})
	for _, want := range []string{"at most 2 messages a minute", "at most 2 new members an hour",
		"past 2 messages a minute", "past 2 joins an hour", "past 2 joins a minute"} {
		if !strings.Contains(two, want) {
			t.Fatalf("a limit of 2: missing %q in:\n%s", want, two)
		}
	}
}

// TestThePauseLogsItsChanges: the pause file is looked for each time, and each change is logged once, in the words of
// whoever holds it.
func TestThePauseLogsItsChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "joins-paused")
	var p Pause
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	p.Start(file)
	if p.Paused(file, "relay", logf) || len(logged) != 0 {
		t.Fatalf("paused with no file: %q", logged)
	}
	os.WriteFile(file, nil, 0o644)
	for range 2 {
		if !p.Paused(file, "relay", logf) {
			t.Fatal("not paused while the file exists")
		}
	}
	os.Remove(file)
	if p.Paused(file, "relay", logf) {
		t.Fatal("paused once the file is gone")
	}
	want := []string{"joins paused: " + file + " exists, so the relay refuses every member.join until it is removed",
		"joins resumed: " + file + " is gone"}
	if fmt.Sprint(logged) != fmt.Sprint(want) {
		t.Fatalf("logged %q, want %q", logged, want)
	}
	if (&Pause{}).Paused("", "relay", logf) {
		t.Fatal("paused with no file named")
	}
}

// TestWatchLogsThePauseWithoutAJoin: Watch notices the pause file appear and go by itself, with no join to look, and
// logs each change once, though joins looking too see the same changes.
func TestWatchLogsThePauseWithoutAJoin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "joins-paused")
	var mu sync.Mutex
	var logged []string
	logf := func(format string, args ...any) {
		mu.Lock()
		logged = append(logged, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	lines := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, logged...) }
	var p Pause
	p.Start(file)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Watch(ctx, file, "host", 10*time.Millisecond, logf); close(done) }()
	defer func() { cancel(); <-done }()
	await := func(n int, what string) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); len(lines()) < n; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("nothing logged within 2 s of the file %s: %q", what, lines())
			}
		}
	}
	os.WriteFile(file, nil, 0o644)
	await(1, "appearing")
	p.Paused(file, "host", logf) // a join looks too
	os.Remove(file)
	await(2, "going")
	time.Sleep(50 * time.Millisecond)
	want := []string{"joins paused: " + file + " exists, so the host refuses every member.join until it is removed",
		"joins resumed: " + file + " is gone"}
	if got := lines(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("logged %q, want %q", got, want)
	}
}
