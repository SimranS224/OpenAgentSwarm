//go:build !unix

package bridge

import "os/exec"

// ownGroup leaves cmd as it is: no sandbox runs a check here, so no check runs.
func ownGroup(*exec.Cmd) {}
