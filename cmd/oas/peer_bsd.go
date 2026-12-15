//go:build darwin || freebsd

package main

import (
	"net"

	"golang.org/x/sys/unix"
)

// peerUID is the uid of the process at the other end of a unix socket's connection, as LOCAL_PEERCRED has it. Tests
// swap it.
var peerUID = func(conn net.Conn) (int, error) {
	return peerFD(conn, func(fd int) (int, error) {
		c, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if err != nil {
			return 0, err
		}
		return int(c.Uid), nil
	})
}
