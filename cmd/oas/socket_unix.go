//go:build unix

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
)

// socketMine refuses a bridge's socket that isn't a socket of this user's: a bridge another user runs is theirs to
// answer as they like.
func socketMine(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s isn't a socket", path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("the bridge's socket %s isn't yours, so oas person doesn't ask it", path)
	}
	return nil
}

// errNotMyBridge marks a connection to a bridge's socket that peerMine refused.
var errNotMyBridge = errors.New("the bridge's socket doesn't answer from a process of yours, so oas person doesn't " +
	"ask it")

// peerMine refuses a connection to a bridge's socket whose other end isn't a process of this user's, which the socket
// file's owner doesn't say: a process that took the socket's place after socketMine looked, say. Where the system
// doesn't say, its error is errNoPeerCredentials as well as errNotMyBridge.
func peerMine(conn net.Conn) error {
	uid, err := peerUID(conn)
	if err != nil {
		return fmt.Errorf("%w: %w", errNotMyBridge, err)
	}
	if uid != os.Getuid() {
		return fmt.Errorf("%w: uid %d answers it", errNotMyBridge, uid)
	}
	return nil
}

// peerFD runs read on conn's descriptor.
func peerFD(conn net.Conn, read func(fd int) (int, error)) (int, error) {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return 0, errors.New("not a socket")
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return 0, err
	}
	uid, rerr := 0, error(nil)
	if err := raw.Control(func(fd uintptr) { uid, rerr = read(int(fd)) }); err != nil {
		return 0, err
	}
	return uid, rerr
}
