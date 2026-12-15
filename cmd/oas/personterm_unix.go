//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"errors"
	"os"
	"strings"
)

// ttyTerm is /dev/tty, the process's controlling terminal.
type ttyTerm struct{ f *os.File }

func openTTY() (personTerm, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if !isTTY(f.Fd()) {
		f.Close()
		return nil, errors.New("/dev/tty isn't a terminal")
	}
	return &ttyTerm{f}, nil
}

func (t *ttyTerm) Write(p []byte) (int, error) { return t.f.Write(p) }
func (t *ttyTerm) Close() error                { return t.f.Close() }
func (t *ttyTerm) flush() error                { return flushInput(int(t.f.Fd())) }

// readLine reads up to a line end a byte at a time, so nothing after the answer is taken from the terminal.
func (t *ttyTerm) readLine() (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 4096 {
		n, err := t.f.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			b = append(b, one[0])
		}
		if err != nil {
			return strings.TrimSuffix(string(b), "\r"), err
		}
	}
	return strings.TrimSuffix(string(b), "\r"), nil
}
