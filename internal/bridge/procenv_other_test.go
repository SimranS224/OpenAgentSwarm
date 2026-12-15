//go:build !darwin

package bridge

import "os"

// processEnv is what a process can read of process pid's environment: elsewhere, /proc's.
func processEnv(pid string) ([]byte, error) {
	return os.ReadFile("/proc/" + pid + "/environ")
}
