//go:build unix && !linux && !darwin && !freebsd

package main

import "net"

// peerUID can't say who is at a socket's other end on this system, so oas person asks no bridge here. Tests swap it.
var peerUID = func(net.Conn) (int, error) {
	return 0, errNoPeerCredentials
}
