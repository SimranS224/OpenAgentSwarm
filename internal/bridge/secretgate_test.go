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

// stickGate leaves the secret gate as a test found it once the test that held it for good ends.
func stickGate(t *testing.T) {
	t.Cleanup(func() {
		secrets.mu.Lock()
		secrets.stuck, secrets.active, secrets.waiting, secrets.next = "", [2]int{}, [2]int{}, 0
		secrets.notifyLocked()
		secrets.mu.Unlock()
	})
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
// other from coming in again, so they take turns, except that a holder comes in beside a holder already in, and a wait
// that gives up lets the other side by.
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
	// A holder comes in beside one already in, though a run waits: a push during a signed-in turn.
	leaveHold2 := in(entered(g, gateHold), "a second holder beside the first while a run waits")
	leaveHold()
	out(run3, "a run while the second holder is in")
	leaveHold2()
	leave3 := in(run3, "the waiting run, once the holders are out")
	hold3 := entered(g, gateHold)
	out(hold3, "a holder while that run is in")
	run4 := entered(g, gateRun)
	out(run4, "a run while a holder waits for its turn")
	leave3()
	leave3() // a leave called twice lets out once
	leaveHold3 := in(hold3, "the holder, before the run that came after it")
	out(run4, "the later run while that holder is in")
	leaveHold3()
	in(run4, "the later run")()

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

// TestAPushDuringASignedInTurnDoesntWaitForTheCheck pushes, as oas repo export does from a turn, while a signed-in
// turn holds the gate and a check waits for the turn to end: the push comes in beside the turn and reaches git, rather
// than waiting behind the check, which waits for the turn, until pushWait. The check comes in once the turn ends.
func TestAPushDuringASignedInTurnDoesntWaitForTheCheck(t *testing.T) {
	gateOn(t)
	gateIdle(t)
	turn, err := secrets.enter(context.Background(), gateHold)
	if err != nil {
		t.Fatal(err)
	}
	defer turn()
	ctx, cancel := context.WithCancel(context.Background())
	check := make(chan func(), 1)
	go func() {
		if leave, err := secrets.enter(ctx, gateRun); err == nil {
			check <- leave
		}
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case leave := <-check:
			leave()
		case <-time.After(time.Second):
		}
	})
	time.Sleep(50 * time.Millisecond)
	was := pushWait
	pushWait = 2 * time.Second
	t.Cleanup(func() { pushWait = was })
	start := time.Now()
	err = pushTo(context.Background(), t.TempDir(), "/nowhere", "HEAD:refs/heads/main")
	if err == nil || strings.Contains(err.Error(), "is running on this machine") || time.Since(start) >= pushWait {
		t.Fatalf("a push during a signed-in turn, a check waiting: %v after %v", err, time.Since(start))
	}
	select {
	case leave := <-check:
		leave()
		t.Fatal("the check came in during the turn")
	default:
	}
	turn()
	select {
	case leave := <-check:
		leave()
	case <-time.After(2 * time.Second):
		t.Fatal("the check didn't come in once the turn ended")
	}
}

// TestATurnWhoseProxyHoldsAPasswordWaitsForTheCheck takes a headless turn through the model proxy while a sandboxed
// run holds the gate: the harness starts with the network's proxy, so when the proxy's address holds a password the
// turn waits for the run, and when it holds none the turn doesn't.
func TestATurnWhoseProxyHoldsAPasswordWaitsForTheCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the harness")
	}
	gateOn(t)
	gateIdle(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\ntouch \"$OAS_TEST_RAN\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, c := range []struct {
		proxy string
		waits bool
	}{{"http://proxy.invalid:8080", false}, {"http://someone:a-password@proxy.invalid:8080", true}} {
		t.Run(strconv.FormatBool(c.waits), func(t *testing.T) {
			for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
				t.Setenv(name, "")
			}
			t.Setenv("all_proxy", c.proxy)
			if netSecret() != c.waits {
				t.Fatalf("netSecret with %q: %v", c.proxy, netSecret())
			}
			ran := filepath.Join(t.TempDir(), "ran")
			t.Setenv("OAS_TEST_RAN", ran)
			leave, err := secrets.enter(context.Background(), gateRun)
			if err != nil {
				t.Fatal(err)
			}
			defer leave()
			st, _ := reviewSwarm(2)
			dir := t.TempDir()
			b := &Bridge{Dir: dir, st: st, log: log.New(io.Discard, "", 0),
				proxy: &modelProxy{URL: "http://127.0.0.1:1", Token: "oas-t"},
				cfg:   Config{Agent: "a1", Harness: "claude-code", Workspace: filepath.Join(dir, "ws")}}
			done := make(chan error, 1)
			go func() { done <- b.takeTurn(context.Background(), "unread inbox", "") }()
			started := func(within time.Duration) bool {
				for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
					if _, err := os.Stat(ran); err == nil {
						return true
					}
				}
				return false
			}
			if c.waits {
				if started(time.Second) {
					t.Fatal("the turn ran beside the check, its proxy's password in its harness's environment")
				}
				leave()
			}
			if !started(10 * time.Second) {
				t.Fatal("the turn's harness didn't run")
			}
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("the turn didn't end")
			}
		})
	}
}

// TestStatusRaisesSandboxOnceTheGateIsStuck checks that the bridge raises SANDBOX where oas status and doctor read it,
// once a sandboxed run's processes outlived every sweep and the secret gate is held for good, and raises it once.
func TestStatusRaisesSandboxOnceTheGateIsStuck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	g := newLoadLog(t, path, 5)
	g.genesis(3)
	g.grow(40, 0.3)
	b, err := Open(loadMembership(t, path, g, 40))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if open := b.Status()["open_alarms"].([]string); len(open) != 0 {
		t.Fatalf("alarms open before the gate stuck: %q", open)
	}
	gateIdle(t)
	stickGate(t)
	secrets.stick("a check's process ran on past the sweep's bound")
	b.Status()
	open := b.Status()["open_alarms"].([]string)
	if len(open) != 1 || !strings.Contains(open[0], "SANDBOX: a sandboxed run's processes outlived every attempt") ||
		!strings.Contains(open[0], "oas stop, then oas start") {
		t.Fatalf("alarms open once the gate stuck: %q", open)
	}
}
