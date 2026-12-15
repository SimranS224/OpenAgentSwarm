package bridge

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// sweepCheck kills every process of this user whose working folder or an open file lies in dirs, a check's tree and
// temporary folder. On macOS a check can leave its process group and session (setsid, and a fork) and so outlive
// the group kill; Seatbelt still holds it, but it would keep running. This finds those that still work in the
// check's folders; one that left them as well, its working folder included, isn't found (docs/protocol.md says so).
// Only this user's processes started since the check did are looked at, so the common case, none, costs one sysctl.
func sweepCheck(since time.Time, dirs ...string) {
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
	if procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid()); err == nil {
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
	out, _ := exec.Command("lsof", args...).Output()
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
