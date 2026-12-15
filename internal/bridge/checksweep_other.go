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

func sweepCheck(time.Time, string, ...string) {}

// runMark is a file only macOS's sandbox uses (seatbelt).
func runMark() (string, error) { return "", nil }
