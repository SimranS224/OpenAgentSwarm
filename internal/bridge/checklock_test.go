//go:build linux || darwin

package bridge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// lockCopy opens the file at path for one bridge, as systemd does for each.
func lockCopy(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// TestBridgesOnAMachineCheckOneAtATime has a check wait, saying why, while another bridge holds the machine's check lock,
// run once that one lets go, and let go after it; and has one that waits stop when it is cancelled.
func TestBridgesOnAMachineCheckOneAtATime(t *testing.T) {
	noSandbox(t)
	saved := machinePoll
	machinePoll = 20 * time.Millisecond
	t.Cleanup(func() { machinePoll = saved })
	path := filepath.Join(t.TempDir(), "checks")
	other := &Bridge{}
	other.ShareChecks(lockCopy(t, path))
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	b.ShareChecks(lockCopy(t, path))
	ctx := context.Background()
	start := func(id string) (*state.Task, *checkJob) {
		t.Helper()
		task := b.submitForTest(id, repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } # " + id + "\n")}, id))
		if _, err := b.VerifyCode(ctx, task); err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		return task, b.checks[id]
	}
	waits := func(task *state.Task) {
		t.Helper()
		if c := b.waitCheck(ctx, task, 300*time.Millisecond).Check; c.Status != CheckQueued ||
			!strings.Contains(c.Why, "one at a time") {
			t.Fatalf("a check while another bridge's runs: %+v", c)
		}
	}
	if !other.tryMachine() {
		t.Fatal("no one held the lock")
	}
	first, _ := start("t-1")
	waits(first)
	other.leaveMachine()
	if c := b.waitCheck(ctx, first, time.Minute).Check; c.Status != CheckPassed || c.Why != "" {
		t.Fatalf("the check once it had the lock: %+v", c)
	}
	for end := time.Now().Add(10 * time.Second); !other.tryMachine(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the check kept the lock after it ended")
		}
	}
	second, job := start("t-2")
	waits(second)
	job.cancel()
	select {
	case <-job.done:
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled check still waits for the lock")
	}
}

// TestARerunWaitingForTheMachineKeepsNoCheckWaiting checks that a re-run waiting for another bridge leaves its own
// bridge's slot to a review check.
func TestARerunWaitingForTheMachineKeepsNoCheckWaiting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checks")
	other, b := &Bridge{}, newCodeRepo(t, checkedRepo).reviewer()
	other.ShareChecks(lockCopy(t, path))
	b.ShareChecks(lockCopy(t, path))
	if !other.tryMachine() {
		t.Fatal("no one held the lock")
	}
	got := make(chan bool, 1)
	go func() { got <- b.rerunSlot(context.Background()) }()
	select {
	case b.checkSlot() <- struct{}{}:
		<-b.checkSlot()
	case <-time.After(10 * time.Second):
		t.Fatal("the re-run holds the slot while it waits for the lock")
	}
	select {
	case <-got:
		t.Fatal("the re-run went ahead without the lock")
	case <-time.After(500 * time.Millisecond):
	}
	other.leaveMachine()
	if !<-got || other.tryMachine() {
		t.Fatal("the re-run doesn't hold the lock it took")
	}
}

// TestTheCheckLockReachesNothingTheBridgeStarts runs this test again as systemd starts a bridge, with two files passed
// to it: it finds its own by name, and a program it starts has neither.
func TestTheCheckLockReachesNothingTheBridgeStarts(t *testing.T) {
	if os.Getenv("OAS_TEST_CHECK_LOCK") != "" {
		f := PassedCheckLock()
		if f == nil {
			t.Fatal("no check lock")
		}
		if err := lockFile(f); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("sh", "-c", "for n in 3 4; do if (: <&$n) 2>/dev/null; then echo has $n; fi; done").
			CombinedOutput(); err != nil || len(out) > 0 {
			t.Fatalf("a program it started: %s%v", out, err)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "checks")
	for _, c := range []struct{ pid, want string }{{"$$", "ok"}, {"1", "no check lock"}} {
		cmd := exec.Command("sh", "-c", "LISTEN_PID="+c.pid+` exec "$0" -test.run='^TestTheCheckLockReachesNothing' -test.v`,
			os.Args[0])
		cmd.Env = append(os.Environ(), "OAS_TEST_CHECK_LOCK=1", "LISTEN_FDS=2", "LISTEN_FDNAMES=other:"+checkLockName)
		cmd.ExtraFiles = []*os.File{lockCopy(t, path+"-other"), lockCopy(t, path)}
		out, err := cmd.CombinedOutput()
		if c.want == "ok" && err != nil || c.want != "ok" && !strings.Contains(string(out), c.want) {
			t.Fatalf("with LISTEN_PID %s: %v\n%s", c.pid, err, out)
		}
	}
}
