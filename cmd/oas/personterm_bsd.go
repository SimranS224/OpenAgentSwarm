//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package main

import "golang.org/x/sys/unix"

// fread is FREAD, the input side for TIOCFLUSH.
const fread = 1

// flushInput discards the terminal's input not yet read: tcflush(fd, TCIFLUSH).
func flushInput(fd int) error { return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, fread) }
