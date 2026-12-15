//go:build unix && !linux && !darwin && !freebsd

package main

import (
	"errors"
	"net"
)

// peerUID can't say who is at a socket's other end on this system, so oas person asks no bridge here.
func peerUID(net.Conn) (int, error) {
	return 0, errors.New("this system doesn't say whose process is at a socket's other end")
}
