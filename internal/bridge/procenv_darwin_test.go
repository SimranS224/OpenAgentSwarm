package bridge

import (
	"strconv"

	"golang.org/x/sys/unix"
)

// processEnv is what a process can read of process pid's arguments and environment: on macOS, KERN_PROCARGS2, which
// ps -E reads.
func processEnv(pid string) ([]byte, error) {
	n, err := strconv.Atoi(pid)
	if err != nil {
		return nil, err
	}
	return unix.SysctlRaw("kern.procargs2", n)
}
