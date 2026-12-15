//go:build !darwin

package bridge

import "time"

// sweepCheck has nothing to do off macOS: on Linux the check's pid namespace ends every process in it with the first
// (bubblewrap), and elsewhere no check runs.
func sweepCheck(time.Time, ...string) {}
