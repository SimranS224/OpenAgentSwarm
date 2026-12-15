//go:build !unix

package bridge

import (
	"os/exec"
	"time"
)

// ownGroup leaves cmd as it is: no sandbox runs a check here, so no check runs.
func ownGroup(*exec.Cmd) {}

// endGroup only calls done here, where no check runs.
func endGroup(_ *exec.Cmd, _ time.Time, _ *checkProcs, _ string, done func(), _ ...string) { done() }
