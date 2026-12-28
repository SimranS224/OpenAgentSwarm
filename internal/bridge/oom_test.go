package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestACheckThatRanOutOfMemoryDidNotFail runs a check that fails while the system's count of processes killed for
// memory rises: it says nothing about the change, so the bridge doesn't call it failed or tell anyone to send the
// change back, and runs it again when it's next asked for. One that fails with the count as it was has failed.
func TestACheckThatRanOutOfMemoryDidNotFail(t *testing.T) {
	noSandbox(t)
	events := filepath.Join(t.TempDir(), "memory.events")
	saved := memoryEvents
	memoryEvents = func() string { return events }
	t.Cleanup(func() { memoryEvents = saved })
	count := func(n string) {
		t.Helper()
		if err := os.WriteFile(events, []byte("low 0\noom 9\noom_kill "+n+"\noom_group_kill 0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count("2")
	repo := newCodeRepo(t, map[string]string{
		CheckFile: "command = [\"sh\", \"scripts/check.sh\"]\ntimeout = \"1m\"\nprotected = [\"scripts\"]\n",
		"scripts/check.sh": "if grep -q '^oom_kill 2$' '" + events + "'; then\n" +
			"  echo 'oom_kill 3' > '" + events + "'\nfi\nexit 1\n",
		"src/answer.sh": "echo 42\n",
	})
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("echo 43\n")}, "a change"))
	rev, tr := verified(t, b, task)
	if c := tr.Check; c.Status != CheckNotRun || c.Exit != nil || !strings.Contains(c.Why, "out of memory") {
		t.Fatalf("a check the system killed part of: %+v", c)
	}
	err := b.trustRefusal(context.Background(), task, rev, false)
	if err == nil || !strings.Contains(err.Error(), "out of memory") || strings.Contains(err.Error(), "Send it back") {
		t.Fatalf("an accept after it: %v", err)
	}
	if _, tr = verified(t, b, task); tr.Check.Status != CheckFailed {
		t.Fatalf("the check run again, with nothing killed: %+v", tr.Check)
	}
}

// TestNoCountOfKilledProcessesIsNone reads a system that keeps no such count.
func TestNoCountOfKilledProcessesIsNone(t *testing.T) {
	saved := memoryEvents
	t.Cleanup(func() { memoryEvents = saved })
	for _, path := range []string{"", filepath.Join(t.TempDir(), "memory.events")} {
		memoryEvents = func() string { return path }
		if n := oomKills(); n != 0 {
			t.Fatalf("%q: %d kills", path, n)
		}
	}
}
