//go:build windows

package main

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// consoleTerm is the console: CONIN$ to read the answer, CONOUT$ to show the question.
type consoleTerm struct{ in, out *os.File }

func openTTY() (personTerm, error) {
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var mode uint32
	if windows.GetConsoleMode(windows.Handle(in.Fd()), &mode) != nil {
		in.Close()
		return nil, errors.New("CONIN$ isn't a console")
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		in.Close()
		return nil, err
	}
	return &consoleTerm{in, out}, nil
}

func (t *consoleTerm) Write(p []byte) (int, error) { return t.out.Write(p) }

func (t *consoleTerm) Close() error {
	t.out.Close()
	return t.in.Close()
}

func (t *consoleTerm) flush() error {
	return windows.FlushConsoleInputBuffer(windows.Handle(t.in.Fd()))
}

func (t *consoleTerm) readLine() (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 4096 {
		n, err := t.in.Read(one)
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
