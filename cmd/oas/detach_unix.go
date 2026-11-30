//go:build !windows

package main

import (
	"os"
	"syscall"
)

// detached starts a bridge in a session of its own, so it outlives the command that started it.
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// stopProcess asks a bridge to stop; it finishes what it is writing first.
func stopProcess(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
