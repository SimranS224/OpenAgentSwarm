package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// gateOn turns the secret gate on for a test, as it is on macOS.
func gateOn(t *testing.T) {
	was := secretGateOn
	secretGateOn = true
	t.Cleanup(func() { secretGateOn = was })
}

// gateIdle waits until no sandboxed run or secret holder an earlier test started still holds the gate: a run holds it
// until the bridge's last look for what it left, a few seconds after it ends.
func gateIdle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		secrets.mu.Lock()
		idle := secrets.active == [2]int{}
		secrets.mu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the secret gate stayed held after the tests before this one")
		}
	}
}

// entered starts g.enter(side) and returns a channel that yields its leave once it comes in.
func entered(g *secretGate, side int) chan func() {
	ch := make(chan func(), 1)
	go func() {
		if leave, err := g.enter(context.Background(), side); err == nil {
			ch <- leave
		}
	}()
	return ch
}

// TestTheSecretGateKeepsRunsAndHoldersApart checks the gate between sandboxed runs and programs holding a secret:
// neither side comes in while the other is in, several of one side may be in at once, a side that waits keeps the
// other from coming in again, so they take turns, and a wait that gives up lets the other side by.
func TestTheSecretGateKeepsRunsAndHoldersApart(t *testing.T) {
	gateOn(t)
	g := &secretGate{}
	in := func(ch chan func(), what string) func() {
		t.Helper()
		select {
		case leave := <-ch:
			return leave
		case <-time.After(2 * time.Second):
			t.Fatalf("%s didn't come in", what)
			return nil
		}
	}
	out := func(ch chan func(), what string) {
		t.Helper()
		select {
		case <-ch:
			t.Fatalf("%s came in", what)
		case <-time.After(100 * time.Millisecond):
		}
	}
	run1 := in(entered(g, gateRun), "the first run")
	run2 := in(entered(g, gateRun), "a second run beside it")
	hold := entered(g, gateHold)
	out(hold, "a holder while runs are in")
	run3 := entered(g, gateRun)
	out(run3, "a run while a holder waits")
	if g.held() || !g.running() {
		t.Fatalf("held %v, running %v", g.held(), g.running())
	}
	run1()
	out(hold, "a holder while one run is still in")
	run2()
	leaveHold := in(hold, "the holder once the runs are out")
	out(run3, "a run while the holder is in")
	if !g.held() || g.running() {
		t.Fatalf("held %v, running %v", g.held(), g.running())
	}
	hold2 := entered(g, gateHold)
	out(hold2, "a second holder while a run waits")
	leaveHold()
	leave3 := in(run3, "the waiting run, before the second holder")
	out(hold2, "the second holder while that run is in")
	leave3()
	leave3() // a leave called twice lets out once
	in(hold2, "the second holder")()

	ctx, cancel := context.WithCancel(context.Background())
	leaveRun := in(entered(g, gateRun), "a run")
	gaveUp := make(chan error, 1)
	go func() {
		_, err := g.enter(ctx, gateHold)
		gaveUp <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-gaveUp; !errors.Is(err, context.Canceled) {
		t.Fatalf("a wait whose context ended: %v", err)
	}
	in(entered(g, gateRun), "a run after the holder gave up")()
	leaveRun()
	in(entered(g, gateHold), "a holder once nothing runs")()

	secretGateOn = false
	leave, err := g.enter(context.Background(), gateRun)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.enter(context.Background(), gateHold); err != nil || g.running() {
		t.Fatalf("off macOS the gate keeps nothing apart: %v", err)
	}
	leave()
}

// TestAPushWaitsForTheSandboxedRuns pushes while a sandboxed run is alive: the push waits for it, and gives up after
// pushWait, saying why, without starting git.
func TestAPushWaitsForTheSandboxedRuns(t *testing.T) {
	gateOn(t)
	gateIdle(t)
	leave, err := secrets.enter(context.Background(), gateRun)
	if err != nil {
		t.Fatal(err)
	}
	was := pushWait
	pushWait = 200 * time.Millisecond
	t.Cleanup(func() { pushWait = was })
	start := time.Now()
	err = pushTo(context.Background(), t.TempDir(), "/nowhere", "HEAD:refs/heads/main")
	if err == nil || !strings.Contains(err.Error(), "is running on this machine") || time.Since(start) < pushWait {
		t.Fatalf("a push beside a sandboxed run: %v after %s", err, time.Since(start))
	}
	leave()
	err = pushTo(context.Background(), t.TempDir(), "/nowhere", "HEAD:refs/heads/main")
	if err == nil || strings.Contains(err.Error(), "is running on this machine") {
		t.Fatalf("a push with no run alive should reach git, and fail there: %v", err)
	}
}

// scanBeside runs a check that reads every process's starting environment for 8 seconds (TestEnvScanProbe), looking
// for values and for a control process's own secret, and calls beside, with a copy of the test binary, once the check
// runs. It returns the check's output, having checked that the scan finished and read the control.
func scanBeside(t *testing.T, values map[string]string, beside func(probe string)) string {
	t.Helper()
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	control := "control-" + stamp
	var hashes []string
	hash := func(label, value string) {
		sum := sha256.Sum256([]byte(value))
		hashes = append(hashes, label+"="+hex.EncodeToString(sum[:]))
	}
	for name, value := range values {
		hash(name, value)
	}
	hash("the control", control)
	tree, tmp := checkDirs(t)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(t.TempDir(), "probe.test")
	if err := os.WriteFile(probe, self, 0o700); err != nil {
		t.Fatal(err)
	}
	inTree := filepath.Join(tmp, "probe.test")
	if err := os.WriteFile(inTree, self, 0o700); err != nil {
		t.Fatal(err)
	}
	held := exec.Command(probe, "-test.run=^TestEnvScanProbe$")
	held.Env = []string{"PATH=/usr/bin:/bin", "OAS_ENV_HOLD=30s", "A_KEY_OF_ITS_OWN=" + control}
	if err := held.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Process.Kill(); held.Wait() })
	t.Setenv("OAS_ENV_SCAN", strings.Join(hashes, ","))
	gateIdle(t)
	go func() { // once the check is in (or a second on, with the gate off, to show what it keeps out)
		for start := time.Now(); !secrets.running() && time.Since(start) < time.Second; {
			time.Sleep(10 * time.Millisecond)
		}
		beside(probe)
	}()
	run := sandboxed(context.Background(), []string{inTree, "-test.run=^TestEnvScanProbe$"}, tree, tmp, false,
		time.Minute, CheckDecl{Env: []string{"OAS_ENV_SCAN"}})
	if run.Status != CheckPassed || !strings.Contains(run.Output, "scanned\n") {
		t.Fatalf("the scan didn't finish: %+v", run)
	}
	if !strings.Contains(run.Output, "found the control\n") {
		t.Fatalf("the check read no process's environment, not even the control's, so it proves nothing:\n%s",
			run.Output)
	}
	return run.Output
}

// TestNoCheckReadsAPushsToken pushes a repository while a check reads every process's starting environment: the push
// waits until the check has ended and the bridge has looked for what it left, so the check never finds the forge's
// token, which git and its remote helper (a program that isn't hardened, as Homebrew's git isn't) start with.
func TestNoCheckReadsAPushsToken(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only on macOS can a check reach another process's environment")
	}
	needSandbox(t)
	token := "ghp_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Setenv("GH_TOKEN", token)
	b := &Bridge{cfg: Config{Agent: "a"}}
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@example.invalid",
		"commit", "-q", "--allow-empty", "-m", "one"}} {
		if _, err := b.git(context.Background(), repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var pushed atomic.Int32
	var after atomic.Bool
	var ended atomic.Int64
	out := scanBeside(t, map[string]string{"GH_TOKEN": token}, func(probe string) {
		os.WriteFile(filepath.Join(bin, "git-remote-slow"), []byte("#!/bin/sh\nOAS_ENV_HOLD=500ms exec "+probe+
			" -test.run=^TestEnvScanProbe$\n"), 0o755)
		pushTo(context.Background(), repo, "slow::nowhere", "HEAD:refs/heads/main")
		pushed.Add(1)
		after.Store(ended.Load() != 0)
	})
	ended.Store(time.Now().UnixNano())
	if strings.Contains(out, "found GH_TOKEN\n") {
		t.Fatalf("a check read the forge's token from a push beside it:\n%s", out)
	}
	deadline := time.Now().Add(30 * time.Second)
	for pushed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if pushed.Load() != 1 || !after.Load() {
		t.Fatalf("the push ran %d times, after the check: %v", pushed.Load(), after.Load())
	}
}

// TestATurnThatSignsInWaitsForTheCheck takes a headless turn without the model proxy, its harness signing in with the
// person's key, while a check reads every process's starting environment: the turn waits until the check has ended,
// so the check never finds the key, and what the turn leaves running with its environment (a server it started, here
// one that left its session) ends with the turn, before another check could read it.
func TestATurnThatSignsInWaitsForTheCheck(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only on macOS can a check reach another process's environment")
	}
	needSandbox(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	key := "sk-ant-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Setenv("ANTHROPIC_API_KEY", key)
	t.Setenv("LITELLM_BASE_URL", "")
	t.Setenv("LITELLM_API_KEY", "")
	leftover := "leftover-" + strconv.FormatInt(time.Now().UnixNano(), 36) + ".test"
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var after atomic.Bool
	var ended atomic.Int64
	done := make(chan error, 1)
	out := scanBeside(t, map[string]string{"ANTHROPIC_API_KEY": key}, func(probe string) {
		left := filepath.Join(bin, leftover)
		self, _ := os.ReadFile(probe)
		os.WriteFile(left, self, 0o700)
		os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"+
			"OAS_ENV_HOLD=60s perl -MPOSIX -e 'fork and exit; POSIX::setsid(); fork and exit; chdir \"/\"; "+
			"exec @ARGV' "+left+" -test.run=^TestEnvScanProbe$\n"+
			"OAS_ENV_HOLD=500ms exec "+probe+" -test.run=^TestEnvScanProbe$\n"), 0o755)
		st, _ := reviewSwarm(2)
		dir := t.TempDir()
		b := &Bridge{Dir: dir, st: st, log: log.New(io.Discard, "", 0),
			cfg: Config{Agent: "a1", Harness: "claude-code", Workspace: filepath.Join(dir, "ws")}}
		err := b.takeTurn(context.Background(), "unread inbox", "")
		after.Store(ended.Load() != 0)
		done <- err
	})
	ended.Store(time.Now().UnixNano())
	if strings.Contains(out, "found ANTHROPIC_API_KEY\n") {
		t.Fatalf("a check read the key a harness signs in with from a turn beside it:\n%s", out)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the turn didn't end")
	}
	if !after.Load() {
		t.Fatal("the turn ended before the check did")
	}
	if pids, _ := exec.Command("pgrep", "-f", leftover).Output(); len(strings.TrimSpace(string(pids))) > 0 {
		exec.Command("pkill", "-f", leftover).Run()
		t.Fatalf("what the turn left running with its environment outlived it: %s", pids)
	}
}
