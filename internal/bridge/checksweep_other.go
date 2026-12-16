//go:build !darwin

package bridge

import (
	"os/exec"
	"time"
)

// checkProcs, watchCheck and sweepCheck have nothing to do off macOS: on Linux the check's pid namespace ends every
// process in it with the first (bubblewrap), and elsewhere no check runs.
type checkProcs struct{}

func watchCheck(*exec.Cmd) *checkProcs { return nil }

func (*checkProcs) end() {}

func sweepCheck(_ time.Time, _ string, done func(), _ ...string) { done() }

// runMark is a file only macOS's sandbox uses (seatbelt).
func runMark() (string, error) { return "", nil }

// endMarked has nothing to do off macOS, where no check reads another process's environment.
func endMarked(time.Time, string) {}
