package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// hopScript is a check's process that leaves the check's process group and session, then never stays one process for
// long: four lines of it each fork, exit and leave their session again, so a sweep that lists the run's processes and
// then kills them aims at processes that have gone. It hops for a minute, or until the file go names exists, when it
// scans every process's starting environment instead (TestEnvScanProbe, run as scan) and writes what it finds to found.
const hopScript = `use POSIX; my ($marker, $go, $found, $scan) = @ARGV; my $end = time + 60; ` +
	`open STDIN, "<", "/dev/null"; open STDOUT, ">", "/dev/null"; open STDERR, ">", "/dev/null"; chdir "/"; ` +
	`fork; fork; while (time < $end) { exit 0 if fork; POSIX::setsid(); last if -e $go } ` +
	`exit 0 unless -e $go; open STDOUT, ">>", $found; exec $scan, "-test.run=^TestEnvScanProbe\$"`

// hopC is hopScript's hopping in C, a generation in a fraction of perl's time, for a minute.
const hopC = `#include <fcntl.h>
#include <time.h>
#include <unistd.h>
int main(void) {
	time_t end = time(0) + 60;
	int null = open("/dev/null", O_RDWR);
	dup2(null, 0); dup2(null, 1); dup2(null, 2); chdir("/");
	fork(); fork();
	while (time(0) < end) {
		if (fork() > 0) _exit(0);
		setsid();
	}
	return 0;
}
`

// hopping lists this user's hoppers running now: the processes named comm started since, but one another process in
// the listing started (a perl of the person's): its parent is launchd, another of them, or gone from the listing, as a
// hopper's is once its line has moved on. pgrep -f can't see them, no more than a sweep that lists and then looks can:
// a hopper has gone by the time it reads its command line.
func hopping(since time.Time, comm string) []unix.KinfoProc {
	procs, err := userProcs()
	if err != nil {
		return nil
	}
	listed, named := map[int32]bool{}, map[int32]bool{}
	for _, p := range procs {
		listed[p.Proc.P_pid] = true
		if unix.ByteSliceToString(p.Proc.P_comm[:]) == comm && !time.UnixMicro(procStart(p)).Before(since) {
			named[p.Proc.P_pid] = true
		}
	}
	var out []unix.KinfoProc
	for _, p := range procs {
		parent := p.Eproc.Ppid
		if named[p.Proc.P_pid] && p.Proc.P_stat != procZombie && (parent == 1 || named[parent] || !listed[parent]) {
			out = append(out, p)
		}
	}
	return out
}

// stillHopping is how many hoppers the most of 50 listings over a tenth of a second shows.
func stillHopping(since time.Time, comm string) int {
	most := 0
	for range 50 {
		most = max(most, len(hopping(since, comm)))
		time.Sleep(2 * time.Millisecond)
	}
	return most
}

// endHoppers stops the hoppers started since, and kills those stopped, until 100 listings in a row show none, as a
// test's last step. It reports whether it ended them.
func endHoppers(since time.Time, comm string) bool {
	for none, tries := 0, 0; none < 100; tries++ {
		if tries > 200000 {
			return false
		}
		left := hopping(since, comm)
		if len(left) == 0 {
			none++
			continue
		}
		none = 0
		for _, p := range left {
			sig := syscall.SIGSTOP
			if p.Proc.P_stat == procStopped {
				sig = syscall.SIGKILL
			}
			syscall.Kill(int(p.Proc.P_pid), sig)
		}
	}
	return true
}

// TestASeatbeltAnswerCountsOnlyWhileItsProcessRuns checks the listing the sweep takes after Seatbelt answers for a
// process: the answer counts only if that listing shows the same process still running and not exiting. The hoppers
// (TestNoCheckOutrunsTheSweep) catch an exiting process trusted only now and then, once in tens of runs.
func TestASeatbeltAnswerCountsOnlyWhileItsProcessRuns(t *testing.T) {
	var then unix.KinfoProc
	then.Proc.P_pid, then.Proc.P_starttime, then.Proc.P_stat = 4242, unix.Timeval{Sec: 1700000000, Usec: 5}, 2
	for name, change := range map[string]func(*unix.KinfoProc){
		"another process at its ID": func(p *unix.KinfoProc) { p.Proc.P_starttime.Usec++ },
		"another ID":                func(p *unix.KinfoProc) { p.Proc.P_pid++ },
		"ended":                     func(p *unix.KinfoProc) { p.Proc.P_stat = procZombie },
		"exiting":                   func(p *unix.KinfoProc) { p.Proc.P_flag |= procExiting },
	} {
		now := then
		change(&now)
		if stillRunning(then, now) {
			t.Errorf("%s: Seatbelt's answer counts", name)
		}
	}
	now := then
	now.Proc.P_flag |= 0x4
	if !stillRunning(then, now) {
		t.Error("the process, still running, isn't taken to be")
	}
}

// TestNoCheckOutrunsTheSweep runs a check whose processes hop (hopScript, then hopC) fifty times each, ten with -short,
// and then lets a program holding a secret in, as a push does: the gate lets it in only once none of the check's
// processes is left, and so none can read its environment. Every tenth time the holder starts with a forge's token and
// perl's hoppers are told to look for it, which one that outlived the sweep would find. A sweep that can't end them
// within its bound holds the gate for good (TestAStuckSweepHoldsTheGate), which fails this test too.
func TestNoCheckOutrunsTheSweep(t *testing.T) {
	needSandbox(t)
	gateIdle(t)
	runs := 50
	if testing.Short() {
		runs = 10
	}
	againWas, boundWas := sweepAgain, sweepBound
	sweepAgain, sweepBound = 200*time.Millisecond, 15*time.Second
	t.Cleanup(func() { sweepAgain, sweepBound = againWas, boundWas })
	// sweeps runs a check of argv(tree, tmp, i) runs times, each time checking that no hopper named comm is left once
	// a holder comes in, and calling beside, if it's set, while the holder is in.
	sweeps := func(t *testing.T, comm string, argv func(tree, tmp string, i int) []string,
		beside func(tmp string, i int)) {
		var waits []time.Duration
		for i := range runs {
			tree, tmp := checkDirs(t)
			since := time.Now()
			t.Cleanup(func() { endHoppers(since, comm) })
			run := sandboxed(context.Background(), argv(tree, tmp, i), tree, tmp, false, time.Minute,
				CheckDecl{Env: []string{"OAS_ENV_SCAN"}})
			if run.Status != CheckPassed {
				t.Fatalf("run %d: %+v", i, run)
			}
			ended := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			leave, err := secrets.enter(ctx, gateHold)
			cancel()
			if err != nil {
				t.Fatalf("run %d: the gate let no holder in: %v", i, err)
			}
			waits = append(waits, time.Since(ended))
			if left := stillHopping(since, comm); left > 0 {
				leave()
				t.Fatalf("run %d: the gate let a holder in %v after the check ended, with %d of its processes running",
					i, time.Since(ended), left)
			}
			if beside != nil {
				beside(tmp, i)
			}
			leave()
		}
		slices.Sort(waits)
		t.Logf("a holder came in %v to %v (median %v) after the check ended", waits[0], waits[len(waits)-1],
			waits[len(waits)/2])
	}

	t.Run("perl", func(t *testing.T) {
		self, err := os.ReadFile(os.Args[0])
		if err != nil {
			t.Fatal(err)
		}
		holder := filepath.Join(t.TempDir(), "holder.test")
		if err := os.WriteFile(holder, self, 0o700); err != nil {
			t.Fatal(err)
		}
		token := "ghp_" + strconv.FormatInt(time.Now().UnixNano(), 36)
		sum := sha256.Sum256([]byte(token))
		t.Setenv("OAS_ENV_SCAN", "GH_TOKEN="+hex.EncodeToString(sum[:]))
		hold := func() *exec.Cmd {
			cmd := exec.Command(holder, "-test.run=^TestEnvScanProbe$")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "OAS_ENV_HOLD=5s", "GH_TOKEN=" + token, holdMark()}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			return cmd
		}
		paths := func(tmp, marker string) (scan, goFile, found string) {
			return filepath.Join(tmp, marker+".test"), filepath.Join(tmp, "go"), filepath.Join(tmp, "found")
		}

		// The test sees hoppers, and a hopper told to look finds the token, outside the sandbox.
		_, tmp := checkDirs(t)
		marker := fmt.Sprintf("oas-hop-%d-control", os.Getpid())
		scan, goFile, found := paths(tmp, marker)
		if err := os.WriteFile(scan, self, 0o700); err != nil {
			t.Fatal(err)
		}
		since := time.Now()
		t.Cleanup(func() { endHoppers(since, "perl"); exec.Command("pkill", "-9", "-f", marker).Run() })
		if err := exec.Command("/usr/bin/perl", "-e", hopScript, marker, goFile, found, scan).Run(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if len(hopping(since, "perl")) == 0 {
			t.Fatal("the test sees no hopper, so it would prove nothing")
		}
		control := hold()
		os.WriteFile(goFile, nil, 0o600)
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if b, _ := os.ReadFile(found); strings.Contains(string(b), "found GH_TOKEN\n") {
				break
			}
		}
		control.Process.Kill()
		control.Wait()
		exec.Command("pkill", "-9", "-f", marker).Run()
		if !endHoppers(since, "perl") {
			t.Fatal("the hoppers run outside the sandbox outlived the test's own end of them")
		}
		if b, _ := os.ReadFile(found); !strings.Contains(string(b), "found GH_TOKEN\n") {
			t.Fatalf("a hopper told to look didn't find the holder's token, so this test would prove nothing: %q", b)
		}

		sweeps(t, "perl", func(tree, tmp string, i int) []string {
			marker := fmt.Sprintf("oas-hop-%d-%d", os.Getpid(), i)
			scan, goFile, found := paths(tmp, marker)
			if i%10 == 9 {
				if err := os.WriteFile(scan, self, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			return []string{"/usr/bin/perl", "-e", hopScript, marker, goFile, found, scan}
		}, func(tmp string, i int) {
			if i%10 != 9 {
				return
			}
			scan, goFile, found := paths(tmp, fmt.Sprintf("oas-hop-%d-%d", os.Getpid(), i))
			cmd := hold()
			os.WriteFile(goFile, nil, 0o600)
			time.Sleep(2 * time.Second)
			cmd.Process.Kill()
			cmd.Wait()
			os.Remove(scan)
			if b, _ := os.ReadFile(found); len(b) > 0 {
				t.Errorf("run %d: what the check left read: %q", i, b)
			}
		})
	})

	t.Run("c", func(t *testing.T) {
		cc, err := exec.LookPath("cc")
		if err != nil {
			t.Skip("needs a C compiler")
		}
		dir := t.TempDir()
		src, bin := filepath.Join(dir, "hop.c"), filepath.Join(dir, "oas-hopctl")
		if err := os.WriteFile(src, []byte(hopC), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(cc, "-O2", "-o", bin, src).CombinedOutput(); err != nil {
			t.Skipf("cc can't build here: %v: %s", err, out)
		}
		built, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		// The test sees hoppers run outside the sandbox, by another name than the check's (oas-hopper), so any it
		// couldn't end isn't taken for the check's.
		since := time.Now()
		t.Cleanup(func() { endHoppers(since, "oas-hopctl") })
		if err := exec.Command(bin).Run(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if len(hopping(since, "oas-hopctl")) == 0 {
			t.Fatal("the test sees no hopper, so it would prove nothing")
		}
		if !endHoppers(since, "oas-hopctl") {
			t.Fatal("the hoppers run outside the sandbox outlived the test's own end of them")
		}
		sweeps(t, "oas-hopper", func(tree, tmp string, i int) []string {
			bin := filepath.Join(tmp, "oas-hopper")
			if err := os.WriteFile(bin, built, 0o700); err != nil {
				t.Fatal(err)
			}
			return []string{bin}
		}, nil)
	})
}

// TestAStuckSweepHoldsTheGate leaves a run's process running past the sweep's bound: the gate stays held, a holder
// waiting for it and every later one is turned away at once, saying why and that the bridge must restart, and so is
// every later check, a push and a signed-in turn, and the bridge raises SANDBOX, which doctor counts as a failure.
func TestAStuckSweepHoldsTheGate(t *testing.T) {
	needSandbox(t)
	gateIdle(t)
	againWas, boundWas := sweepAgain, sweepBound
	sweepAgain, sweepBound = 200*time.Millisecond, 0
	t.Cleanup(func() { sweepAgain, sweepBound = againWas, boundWas })
	stickGate(t)
	tree, tmp := checkDirs(t)
	mark, err := runMark()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(mark) })
	marker := "oas-stuck-" + filepath.Base(filepath.Dir(tree))
	ready := filepath.Join(tmp, "ready")
	argv, err := checkSandbox([]string{"/usr/bin/perl", "-e", `use POSIX; my ($marker, $ready) = @ARGV; ` +
		`fork and exit; POSIX::setsid(); fork and exit; chdir "/"; close STDIN; close STDOUT; close STDERR; ` +
		`open my $f, ">", $ready; close $f; sleep 60`, marker, ready}, tree, tmp, mark, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	leave, err := secrets.enter(context.Background(), gateRun)
	if err != nil {
		t.Fatal(err)
	}
	since := time.Now()
	t.Cleanup(func() { endHoppers(since, "perl") })
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = tree, checkEnv(tmp, nil)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run's process didn't start")
		}
	}
	waiting := make(chan error, 1)
	go func() {
		_, err := secrets.enter(context.Background(), gateHold)
		waiting <- err
	}()
	time.Sleep(50 * time.Millisecond)
	released := make(chan struct{})
	sweepCheck(since, mark, func() { close(released); leave() }, tree, tmp)
	select {
	case err := <-waiting:
		if !errors.As(err, new(gateStuck)) || !strings.Contains(err.Error(), "oas stop, then oas start") {
			t.Fatalf("a holder waiting for the gate: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a holder waiting for the gate still waits")
	}
	if !secrets.running() || secrets.stuckWhy() == "" {
		t.Fatalf("running %v, stuck %q", secrets.running(), secrets.stuckWhy())
	}
	if _, err := secrets.enter(context.Background(), gateHold); !errors.As(err, new(gateStuck)) {
		t.Fatalf("a holder after the gate stuck: %v", err)
	}
	if err := pushTo(context.Background(), t.TempDir(), "/nowhere", "HEAD:refs/heads/main"); err == nil ||
		!strings.Contains(err.Error(), "oas stop, then oas start") {
		t.Fatalf("a push: %v", err)
	}
	tree2, tmp2 := checkDirs(t)
	if run := sandboxed(context.Background(), []string{"true"}, tree2, tmp2, false, time.Minute, CheckDecl{}); run.Status != CheckNotRun ||
		!strings.Contains(run.Why, "runs no check") {
		t.Fatalf("a check: %+v", run)
	}
	b := &Bridge{}
	b.mu.Lock()
	b.sandboxAlarmLocked()
	b.sandboxAlarmLocked()
	alarms := b.openAlarmsLocked()
	b.mu.Unlock()
	if len(alarms) != 1 || !strings.Contains(alarms[0], "SANDBOX: ") {
		t.Fatalf("alarms: %q", alarms)
	}
	// The bridge keeps sweeping what the run left; the gate stays held all the same.
	for deadline := time.Now().Add(15 * time.Second); len(hopping(since, "perl")) > 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the bridge stopped sweeping what the run left")
		}
	}
	time.Sleep(sweepAgain + time.Second)
	select {
	case <-released:
		t.Fatal("the gate let go")
	default:
	}
	if !secrets.running() || secrets.stuckWhy() == "" {
		t.Fatalf("once the run's process ended: running %v, stuck %q", secrets.running(), secrets.stuckWhy())
	}
}

// TestARunHoldsTheGateUntilItsLastSweep runs a check that ends at once: as it returns, and until the bridge has
// looked for what it left once more, sweepAgain later, no program holding a secret starts.
func TestARunHoldsTheGateUntilItsLastSweep(t *testing.T) {
	needSandbox(t)
	gateIdle(t)
	was := sweepAgain
	sweepAgain = time.Second
	t.Cleanup(func() { sweepAgain = was })
	tree, tmp := checkDirs(t)
	run := sandboxed(context.Background(), []string{"true"}, tree, tmp, false, time.Minute, CheckDecl{})
	ended := time.Now()
	if run.Status != CheckPassed {
		t.Fatalf("%+v", run)
	}
	if !secrets.running() {
		t.Fatal("the gate let go as the check returned, before the bridge looked again for what it left")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if leave, err := secrets.enter(ctx, gateHold); err == nil {
		leave()
		t.Fatal("a holder came in before the run's last sweep")
	}
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	leave, err := secrets.enter(ctx, gateHold)
	if err != nil {
		t.Fatal(err)
	}
	leave()
	if waited := time.Since(ended); waited < sweepAgain-100*time.Millisecond {
		t.Fatalf("a holder came in %v after the check ended, before its last sweep", waited)
	}
}
