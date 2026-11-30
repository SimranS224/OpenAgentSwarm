package main

import (
	"os"
	"testing"
)

// TestDevNullIsNoTerminal checks that /dev/null and a pipe, which an agent's shell gives a command, don't pass as the
// terminal a person's decision needs: /dev/null is a character device, but answers no terminal ioctl.
func TestDevNullIsNoTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if isTerminal(null) || isTerminal(r) {
		t.Fatalf("/dev/null %v, a pipe %v: neither is a terminal", isTerminal(null), isTerminal(r))
	}
}
