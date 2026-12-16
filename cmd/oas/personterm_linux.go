package main

import "golang.org/x/sys/unix"

// flushInput discards the terminal's input not yet read: tcflush(fd, TCIFLUSH).
func flushInput(fd int) error { return unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH) }
