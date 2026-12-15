//go:build !unix

package main

import (
	"errors"
	"net"
	"os"
)

// socketMine checks only that the socket is there where a file's owner isn't read: on Windows the membership folder
// it is in sits in the user's profile, whose access list keeps it to the user.
func socketMine(path string) error {
	_, err := os.Lstat(path)
	return err
}

// errNotMyBridge marks a connection to a bridge's socket that peerMine refused.
var errNotMyBridge = errors.New("the bridge's socket doesn't answer from a process of yours")

// peerMine accepts any connection where the socket sits in the user's profile, as socketMine says.
func peerMine(net.Conn) error { return nil }
