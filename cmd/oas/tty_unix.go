//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import "golang.org/x/sys/unix"

// isTTY reports whether fd is a terminal: a terminal answers the termios ioctl; /dev/null, a pipe or a file don't.
func isTTY(fd uintptr) bool {
	_, err := unix.IoctlGetTermios(int(fd), ioctlReadTermios)
	return err == nil
}

// ttyWidth is the terminal fd's width in columns, or 0 when it isn't a terminal or doesn't say.
func ttyWidth(fd uintptr) int {
	ws, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	if err != nil {
		return 0
	}
	return int(ws.Col)
}

// readHidden reads a line from the terminal fd without echoing it. Off a terminal it reads the line as it comes.
func readHidden(fd uintptr) (string, error) {
	old, err := unix.IoctlGetTermios(int(fd), ioctlReadTermios)
	if err != nil {
		return readLine()
	}
	quiet := *old
	quiet.Lflag &^= unix.ECHO
	quiet.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(int(fd), ioctlWriteTermios, &quiet); err != nil {
		return readLine()
	}
	defer unix.IoctlSetTermios(int(fd), ioctlWriteTermios, old)
	return readLine()
}
