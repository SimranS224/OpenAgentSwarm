package bridge

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// On macOS a check can leave its process group and session (setsid, and a fork) and so outlive the group kill;
// Seatbelt still holds it, but it would keep running. watchCheck follows a check's processes while it runs, and
// sweepCheck finds those Seatbelt says are the run's, and those that still work in its folders, once it has ended.

// checkPoll is how often watchCheck lists this user's processes.
const checkPoll = 200 * time.Millisecond

// checkProcs are the processes of a check that watchCheck has seen: its first, and each seen with a parent among them,
// by pid and start time, so a pid used again names no other process.
type checkProcs struct {
	seen map[int32]int64
	stop chan struct{}
	done chan struct{}
}

// watchCheck follows the processes cmd starts, from its first, until end. One that leaves its session and its parent
// between two polls (forks, and the parent exits at once) isn't seen; it still runs under the run's sandbox, by which
// sweepCheck finds and ends it.
func watchCheck(cmd *exec.Cmd) *checkProcs {
	if cmd.Process == nil {
		return nil
	}
	w := &checkProcs{seen: map[int32]int64{}, stop: make(chan struct{}), done: make(chan struct{})}
	root := int32(cmd.Process.Pid)
	if procs, err := userProcs(); err == nil {
		for _, p := range procs {
			if p.Proc.P_pid == root {
				w.seen[root] = procStart(p)
			}
		}
	}
	go func() {
		defer close(w.done)
		t := time.NewTicker(checkPoll)
		defer t.Stop()
		for {
			select {
			case <-w.stop:
				return
			case <-t.C:
				w.poll()
			}
		}
	}()
	return w
}

// end stops following the check and kills every process of it still running, listing them again until none is.
func (w *checkProcs) end() {
	if w == nil {
		return
	}
	close(w.stop)
	<-w.done
	for range 10 {
		alive := w.poll()
		if len(alive) == 0 {
			return
		}
		for _, pid := range alive {
			syscall.Kill(int(pid), syscall.SIGKILL)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// poll adds the processes started since the last poll by one already seen, and returns those of the check still
// running.
func (w *checkProcs) poll() []int32 {
	procs, err := userProcs()
	if err != nil {
		return nil
	}
	const zombie = 5 // SZOMB: ended, not yet reaped
	running := map[int32]int64{}
	for _, p := range procs {
		if p.Proc.P_stat != zombie {
			running[p.Proc.P_pid] = procStart(p)
		}
	}
	for pid, start := range w.seen {
		if s, ok := running[pid]; ok && s != start { // the pid names another process now
			delete(w.seen, pid)
		}
	}
	for grew := true; grew; {
		grew = false
		for _, p := range procs {
			pid, parent := p.Proc.P_pid, p.Eproc.Ppid
			if _, ok := w.seen[pid]; ok {
				continue
			}
			if start, ok := w.seen[parent]; ok && running[parent] == start && procStart(p) >= start {
				w.seen[pid], grew = procStart(p), true
			}
		}
	}
	var alive []int32
	for pid, start := range w.seen {
		if s, ok := running[pid]; ok && s == start && int(pid) != os.Getpid() {
			alive = append(alive, pid)
		}
	}
	return alive
}

// userProcs lists this user's processes.
func userProcs() ([]unix.KinfoProc, error) {
	return unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
}

// procStart is when p started, in microseconds.
func procStart(p unix.KinfoProc) int64 {
	return p.Proc.P_starttime.Sec*1e6 + int64(p.Proc.P_starttime.Usec)
}

// runMark makes the file only this run's sandbox may write besides its folders (seatbelt), by which sweepRun tells
// its processes from every other's: a file of its own in the bridge's temporary folder.
func runMark() (string, error) {
	f, err := os.CreateTemp("", "oas-run-")
	if err != nil {
		return "", err
	}
	f.Close()
	return realPath(f.Name()), nil
}

// sweepCheck ends what watchCheck didn't see of a run: every process this run's sandbox holds (sweepRun), wherever
// it went, then every one whose working folder or an open file lies in dirs, a check's tree and temporary folder.
// It sweeps the run's processes again a few seconds later, then removes mark and calls done.
func sweepCheck(since time.Time, mark string, done func(), dirs ...string) {
	if mark == "" {
		sweepDirs(since, dirs...)
		done()
		return
	}
	sweepRun(since, mark)
	sweepDirs(since, dirs...)
	time.AfterFunc(sweepAgain, func() {
		sweepRun(since, mark)
		os.Remove(mark)
		done()
	})
}

// sweepRun kills every process of this user started since the run did whose sandbox lets it write mark, and so is
// the run's, its profile alone naming the file, but not mark's folder, which a sandbox that lets it write anywhere
// (or none) would; it lists them again until none is left. Seatbelt says so (sandbox_check) however the process left
// the run's process group, session and folders.
func sweepRun(since time.Time, mark string) {
	me, folder := os.Getpid(), filepath.Dir(mark)
	for range 10 {
		procs, err := userProcs()
		if err != nil {
			return
		}
		killed := 0
		for _, p := range procs {
			pid := int(p.Proc.P_pid)
			if pid == me || time.Unix(p.Proc.P_starttime.Unix()).Before(since.Add(-time.Second)) {
				continue
			}
			if sandboxCheck(pid, "", "") == 1 && sandboxCheck(pid, "file-write-data", mark) == 0 &&
				sandboxCheck(pid, "file-write-data", folder) == 1 {
				syscall.Kill(pid, syscall.SIGKILL)
				killed++
			}
		}
		if killed == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// sweepDirs kills every process of this user whose working folder or an open file lies in dirs, which watchCheck
// didn't see. Only this user's processes started since the check did are looked at, so the common case, none, costs
// one sysctl.
func sweepDirs(since time.Time, dirs ...string) {
	var prefixes []string
	for _, d := range dirs {
		if d != "" {
			prefixes = append(prefixes, d, realPath(d))
		}
	}
	if len(prefixes) == 0 {
		return
	}
	me, pid := os.Getpid(), 0
	args := []string{"-n", "-P", "-w", "-F", "pn"}
	if procs, err := userProcs(); err == nil {
		var pids []string
		for _, p := range procs {
			started := time.Unix(p.Proc.P_starttime.Unix())
			if int(p.Proc.P_pid) != me && !started.Before(since.Add(-time.Second)) {
				pids = append(pids, strconv.Itoa(int(p.Proc.P_pid)))
			}
		}
		if len(pids) == 0 {
			return
		}
		args = append(args, "-p", strings.Join(pids, ","))
	} else {
		args = append(args, "-u", strconv.Itoa(os.Getuid()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), lsofTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", args...)
	cmd.Env = childEnv(nil)
	out, _ := cmd.Output()
	kill := map[int]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n") && pid > 0 && pid != me:
			for _, p := range prefixes {
				if name := line[1:]; name == p || strings.HasPrefix(name, p+"/") {
					kill[pid] = true
				}
			}
		}
	}
	for p := range kill {
		syscall.Kill(p, syscall.SIGKILL)
	}
}

// lsofTimeout bounds sweepCheck's lsof, which a file system that doesn't answer (a network mount) can hold up.
const lsofTimeout = 30 * time.Second

// endMarked kills every process of this user started since whose starting environment holds the variable mark
// (KERN_PROCARGS2, which a check could read too): what a program the bridge started with a secret left running, such
// as a credential cache or a server a headless turn started. It lists them again until none is left.
func endMarked(since time.Time, mark string) {
	me, want := os.Getpid(), []byte(mark)
	for range 10 {
		procs, err := userProcs()
		if err != nil {
			return
		}
		killed := 0
		for _, p := range procs {
			pid := int(p.Proc.P_pid)
			if pid == me || time.Unix(p.Proc.P_starttime.Unix()).Before(since.Add(-time.Second)) {
				continue
			}
			if args, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && bytes.Contains(args, want) &&
				syscall.Kill(pid, syscall.SIGKILL) == nil {
				killed++
			}
		}
		if killed == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
