//go:build !darwin

package bridge

// hideStartingEnvironment has nothing to hide where no check reaches another process's environment: on Linux the
// check has a process namespace of its own.
func hideStartingEnvironment() error { return nil }
