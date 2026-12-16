//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestPersonCodeAtATerminal checks, at a pseudo-terminal the test drives as a person would, that bind signs only once
// the code it shows there is typed: yes, which a program in the same session can put in the terminal's input without
// seeing the screen, or a code other than the one shown, signs nothing; the code shown signs. Each answer is typed
// again until bind ends, so one typed before bind discards what was typed ahead is followed by one it reads. Each case
// runs the test binary again, about a second under -race, so -short, as on macOS's runners, runs the first and last.
func TestPersonCodeAtATerminal(t *testing.T) {
	if os.Getenv("OAS_TEST_PTY_CHILD") == "1" {
		w := newPersonWorld(t)
		w.as("founder")
		if err := personInit(io.Discard, false, false, true, false, "", ""); err != nil {
			t.Fatal(err)
		}
		openPersonTerm = openTTY
		err := personBind(io.Discard, pSwarm, pFounder, true, "", false, false, "", nil)
		switch {
		case errors.Is(err, errSaid) && w.keygen.signs() == 0:
			os.Stdout.WriteString("child: nothing signed\n")
		case err == nil && w.keygen.signs() > 0:
			os.Stdout.WriteString("child: signed\n")
		default:
			t.Fatalf("bind: %v, %d signatures", err, w.keygen.signs())
		}
		return
	}
	other := func(code string) string {
		b := []byte(code)
		for i := range b {
			b[i] = codeLetters[(strings.IndexByte(codeLetters, b[i])+1)%len(codeLetters)]
		}
		return string(b)
	}
	cases := []struct {
		name  string
		typed func(code string) string
		want  string
	}{
		{"yes", func(string) string { return "yes" }, "child: nothing signed"},
		{"a code other than the one shown", other, "child: nothing signed"},
		{"the code shown, in lower case", strings.ToLower, "child: signed"},
		{"the code shown", func(code string) string { return code }, "child: signed"},
	}
	if testing.Short() {
		cases = append(cases[:1:1], cases[3])
	}
	for _, c := range cases {
		if out, shown := driveTerminal(t, c.typed); !strings.Contains(out, c.want) {
			t.Errorf("%s typed: %s\nterminal:\n%s", c.name, out, shown)
		}
	}
}

var signPrompt = regexp.MustCompile(`Type ([A-Z0-9]{5}) to sign it: `)

// driveTerminal runs this test again as bind at a pseudo-terminal and, once bind shows its code, types what typed makes
// of it, again every 100 ms until bind ends; it returns what the child printed and what the terminal showed.
func driveTerminal(t *testing.T, typed func(code string) string) (string, string) {
	t.Helper()
	master, tty, err := openPTY()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPersonCodeAtATerminal$", "-test.count=1")
	cmd.Env = append(os.Environ(), "OAS_TEST_PTY_CHILD=1")
	var out bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	err = cmd.Start()
	tty.Close()
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var shown bytes.Buffer
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			mu.Lock()
			shown.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("the child: %v", err)
			}
			return out.String(), shown.String()
		case <-tick.C:
			mu.Lock()
			m := signPrompt.FindStringSubmatch(shown.String())
			mu.Unlock()
			if m != nil {
				master.Write([]byte(typed(m[1]) + "\n"))
			}
		}
	}
}
