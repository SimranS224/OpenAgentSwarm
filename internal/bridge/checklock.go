package bridge

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// checkLockName is the name systemd passes a machine's check lock to each of its bridges under (OpenFile= in their
// units).
const checkLockName = "oas-checks"

// PassedCheckLock is the machine's check lock as systemd opened it for this bridge, or nil: the bridges it's passed to
// run one check at a time between them. A path a bridge could open would do as well were it not that its agent, the
// same user, could open and lock it too. Every file systemd passed is kept from what the bridge starts, an agent among
// them. Call it before the bridge starts anything or hides its environment.
func PassedCheckLock() *os.File {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return nil
	}
	n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	names := strings.Split(os.Getenv("LISTEN_FDNAMES"), ":")
	var lock *os.File
	for i := range n {
		fd := 3 + i
		closeOnExec(fd)
		if i < len(names) && names[i] == checkLockName {
			lock = os.NewFile(uintptr(fd), checkLockName)
		}
	}
	return lock
}

// ShareChecks has the bridge run a check only while it holds the lock f, which may be nil. Call it before Serve.
func (b *Bridge) ShareChecks(f *os.File) { b.machineChecks = f }

// tryMachine takes the machine's check lock and says whether this bridge may run a check. A bridge that shares none
// always may, and so may one that can't lock it: a check matters more than its place in the line.
func (b *Bridge) tryMachine() bool {
	if b.machineChecks == nil {
		return true
	}
	err := lockFile(b.machineChecks)
	if err != nil && !errors.Is(err, errLocked) {
		b.log.Printf("this machine's check lock can't be locked, so a check doesn't wait for the other bridges': %v", err)
	}
	return !errors.Is(err, errLocked)
}

// waitMachine waits until this bridge may run a check on its machine, calling waiting once if it has to, and says
// whether it may before ctx ends. The lock it waits for goes with that bridge's check, whose timeouts bound it, or
// with that bridge.
func (b *Bridge) waitMachine(ctx context.Context, waiting func()) bool {
	for first := true; !b.tryMachine(); first = false {
		if first {
			waiting()
		}
		select {
		case <-time.After(machinePoll):
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// leaveMachine lets another bridge run its check.
func (b *Bridge) leaveMachine() {
	if b.machineChecks != nil {
		unlockFile(b.machineChecks)
	}
}

// machinePoll is how often a bridge waiting for the machine's check lock tries it.
var machinePoll = time.Second
