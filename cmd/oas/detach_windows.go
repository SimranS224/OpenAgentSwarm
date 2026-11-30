package main

import (
	"os"
	"syscall"
)

// detached starts a bridge apart from the console that started it, so it outlives the command.
func detached() *syscall.SysProcAttr {
	const detachedProcess = 0x00000008
	return &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}

// stopProcess stops a bridge. Windows has no SIGTERM for another process, so it ends it; the bridge's writes are
// durable (each is synced before it is used), as they are when a crash ends it.
func stopProcess(p *os.Process) error { return p.Kill() }
