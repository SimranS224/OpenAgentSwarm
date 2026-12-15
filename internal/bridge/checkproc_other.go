//go:build !unix

package bridge

import (
	"os/exec"
	"time"
)

// ownGroup leaves cmd as it is: no sandbox runs a check here, so no check runs.
func ownGroup(*exec.Cmd) {}

// endGroup does nothing here, where no check runs.
func endGroup(*exec.Cmd, time.Time, *checkProcs, ...string) {}
