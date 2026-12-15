//go:build unix

package bridge

import (
	"os/exec"
	"syscall"
	"time"
)

// ownGroup runs cmd in a session of its own, whose process group a cancel kills whole, so a check's children end with
// it. The session leaves it no controlling terminal: nothing it runs can reach the terminal of a bridge started in
// the foreground, to type into it, say.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// endGroup kills what is left of cmd's process group once it has ended, as a check that exits leaving children
// running in the background, then every process of it procs saw still running, and then whatever else sweepCheck
// finds of the run (its sandbox may write mark) or still at work in dirs, of what started since. It calls done once
// sweepCheck has looked for the last time.
func endGroup(cmd *exec.Cmd, since time.Time, procs *checkProcs, mark string, done func(), dirs ...string) {
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	procs.end()
	sweepCheck(since, mark, done, dirs...)
}
