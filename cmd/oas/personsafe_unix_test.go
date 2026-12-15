//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSafePath checks the rule a program oas person runs must pass, OpenSSH's safe_path: a file, or a folder above
// it, that another user may write is refused, links are resolved before the check, and the resolved path is the one
// run.
func TestSafePath(t *testing.T) {
	dir := t.TempDir()
	open := filepath.Join(dir, "open")
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o777)
	inOpen := filepath.Join(open, "ssh-keygen")
	os.WriteFile(inOpen, []byte("#!/bin/sh\n"), 0o755)
	closed := filepath.Join(dir, "closed")
	os.Mkdir(closed, 0o700)
	writable := filepath.Join(closed, "ssh-keygen")
	os.WriteFile(writable, []byte("#!/bin/sh\n"), 0o755)
	os.Chmod(writable, 0o777)
	link := filepath.Join(closed, "link")
	os.Symlink(writable, link)
	for _, c := range []struct{ name, path, names string }{
		{"a file in a folder anyone may write", inOpen, open},
		{"a file anyone may write", writable, writable},
		{"a link to a file anyone may write", link, writable},
		{"a relative path", "bin/ssh-keygen", "absolute"},
		{"a folder", closed, "isn't a file"},
	} {
		if _, err := safePath(c.path); err == nil || !strings.Contains(err.Error(), c.names) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	sh, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := safePath("/bin/sh"); err != nil || got != sh {
		t.Errorf("/bin/sh: %q, %v", got, err)
	}
	toSh := filepath.Join(open, "sh")
	os.Symlink("/bin/sh", toSh)
	if got, err := safePath(toSh); err != nil || got != sh {
		t.Errorf("a link to /bin/sh, in a folder anyone may write, runs %q (%v), not /bin/sh itself", got, err)
	}
	if fi, err := os.Stat("/tmp"); err == nil && fi.Mode()&os.ModeSticky != 0 && fi.Mode().Perm()&0o002 != 0 {
		tmp, err := os.MkdirTemp("/tmp", "safe")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(tmp)
		prog := filepath.Join(tmp, "ssh-keygen")
		os.WriteFile(prog, []byte("#!/bin/sh\n"), 0o755)
		if _, err := safePath(prog); err == nil || !strings.Contains(err.Error(), "writable by its group or others") {
			t.Errorf("a program under /tmp: %v", err)
		}
		if err := homeOwned(filepath.Join(tmp, "person")); err != nil {
			t.Errorf("a person home in a folder of one's own under /tmp: %v", err)
		}
	}
}

// writeTrojan writes an ssh-keygen into a folder anyone may write, which leaves a mark when it runs.
func writeTrojan(t *testing.T, dir string) (prog, mark string) {
	evil := filepath.Join(dir, "evil")
	os.Mkdir(evil, 0o700)
	os.Chmod(evil, 0o777)
	prog, mark = filepath.Join(evil, "ssh-keygen"), filepath.Join(dir, "ran")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\ntouch "+mark+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog, mark
}

// TestPersonRunsNoSwappableProgram checks oas person runs no ssh-keygen or security-key provider that another user
// could have swapped: not one found first on PATH, nor one named with --ssh-keygen or --sk-provider, nor one
// person.json names, which is checked again before every run.
func TestPersonRunsNoSwappableProgram(t *testing.T) {
	w := newPersonWorld(t)
	prog, mark := writeTrojan(t, w.home)
	provider := filepath.Join(filepath.Dir(prog), "provider.so")
	os.WriteFile(provider, []byte("not a library"), 0o644)
	refused := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "can't be run as the person") || len(w.keygen.calls) != 0 {
			t.Errorf("%s: %v, %d runs of ssh-keygen", name, err, len(w.keygen.calls))
		}
		if _, err := os.Stat(mark); err == nil {
			t.Fatalf("%s: the trojan ran", name)
		}
	}
	w.as("onpath")
	keepLook := lookSSHKeygen
	lookSSHKeygen = keepLookSSHKeygen
	t.Setenv("PATH", filepath.Dir(prog)+string(os.PathListSeparator)+"/usr/bin:/bin")
	refused("ssh-keygen first on PATH", personInit(io.Discard, false, false, false, false, "", ""))
	lookSSHKeygen = keepLook

	w.as("named")
	refused("--ssh-keygen", personInit(io.Discard, false, false, false, false, "", prog))
	w.as("provider")
	refused("--sk-provider", personInit(io.Discard, true, false, true, false, provider, ""))

	home := w.as("recorded")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "person.json"))
	var rec map[string]any
	json.Unmarshal(raw, &rec)
	rec["ssh_keygen"] = prog
	raw, _ = json.Marshal(rec)
	os.WriteFile(filepath.Join(home, "person.json"), raw, 0o600)
	runs := len(w.keygen.calls)
	w.typing("yes")
	var out bytes.Buffer
	err := personBind(&out, pSwarm, pFounder, true, "", false, false, "", nil)
	if err == nil || !strings.Contains(err.Error(), "can't be run as the person") || len(w.keygen.calls) != runs {
		t.Errorf("bind with person.json naming a swappable ssh-keygen: %v", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("bind ran the trojan")
	}
}

// keepLookSSHKeygen is the lookSSHKeygen oas ships, for tests that swap it back in.
var keepLookSSHKeygen = lookSSHKeygen

// TestPersonHomeNotSwappable checks a person home that a link stands for, or that sits in a folder another user may
// change, is refused: whoever can rename the folder above a home can put another home, and key, in its place.
func TestPersonHomeNotSwappable(t *testing.T) {
	w := newPersonWorld(t)
	real := filepath.Join(w.home, "real")
	os.Mkdir(real, 0o700)
	link := filepath.Join(w.home, "link")
	os.Symlink(real, link)
	if err := homeOwned(link); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("a home that is a link: %v", err)
	}
	t.Setenv(personHomeEnv, link)
	if err := personInit(io.Discard, false, false, false, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "is a link") {
		t.Errorf("init in a home that is a link: %v", err)
	}

	open := filepath.Join(w.home, "open")
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o777)
	t.Setenv(personHomeEnv, filepath.Join(open, "person"))
	if err := personInit(io.Discard, false, false, false, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "can swap the folder itself") || len(w.keygen.calls) != 0 {
		t.Errorf("init in a folder anyone may write: %v", err)
	}
	if _, err := os.Stat(filepath.Join(open, "person", "key")); err == nil {
		t.Error("init made a key in a folder anyone may write")
	}

	os.Chmod(open, 0o700)
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	os.Chmod(open, 0o777)
	if err := personStatus(io.Discard, false); err == nil || !strings.Contains(err.Error(), "can swap the folder") {
		t.Errorf("status, once the folder above the home is anyone's to write: %v", err)
	}
	os.Chmod(open, 0o700)

	os.Symlink(open, filepath.Join(w.home, "via"))
	t.Setenv(personHomeEnv, filepath.Join(w.home, "via", "person"))
	if err := personStatus(io.Discard, false); err != nil {
		t.Errorf("a home under a link to a folder of one's own: %v", err)
	}
}

// TestSocketMine checks oas person asks only a bridge's socket of this user's: a file in its place isn't asked.
func TestSocketMine(t *testing.T) {
	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "f")
	os.WriteFile(file, nil, 0o600)
	if err := socketMine(file); err == nil || !strings.Contains(err.Error(), "isn't a socket") {
		t.Errorf("a file: %v", err)
	}
	if err := socketMine(filepath.Join(dir, "none")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no socket: %v", err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := socketMine(filepath.Join(dir, "s")); err != nil {
		t.Errorf("this user's socket: %v", err)
	}
}

// TestPersonNeedsATerminal checks a person-key command run with no terminal, as an agent's tools run commands,
// refuses rather than reading its answer from stdin, OAS_PERSON=1 or not. It runs itself again in a session of its
// own, which has no controlling terminal.
func TestPersonNeedsATerminal(t *testing.T) {
	if os.Getenv("OAS_TEST_TTY_CHILD") == "1" {
		_, ttyErr := openTTY()
		err := runPerson([]string{"bind", "--swarm", pSwarm, "--principal", pFounder, "--root"})
		if ttyErr == nil || err == nil || !strings.Contains(err.Error(), "this process has none") ||
			!strings.Contains(err.Error(), "OAS_PERSON=1 doesn't stand in") {
			os.Stdout.WriteString("child: " + strings.ReplaceAll(errString(ttyErr)+" | "+errString(err), "\n", " "))
			os.Exit(1)
		}
		os.Stdout.WriteString("child refused\n")
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestPersonNeedsATerminal$", "-test.count=1")
	cmd.Env = append(os.Environ(), "OAS_TEST_TTY_CHILD=1", "OAS_PERSON=1", "OAS_AGENT_SESSION=", "CLAUDECODE=",
		personHomeEnv+"="+filepath.Join(t.TempDir(), "person"))
	cmd.Stdin = strings.NewReader("yes\nyes\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "child refused") {
		t.Fatalf("with no terminal and yes on stdin: %v\n%s", err, out)
	}
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

// TestKeygenEnvAsksNoAgent checks the environment oas person gives ssh-keygen leaves it no ssh-agent to sign through:
// with a key loaded in an agent the caller's environment names, ssh-keygen signs through it, and with keygenEnv's it
// can't, so a key an agent process loaded never signs a binding.
func TestKeygenEnvAsksNoAgent(t *testing.T) {
	for _, p := range []string{"ssh-agent", "ssh-add", "ssh-keygen"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("%s isn't installed", p)
		}
	}
	dir, err := os.MkdirTemp("", "ag")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	key, sock := filepath.Join(dir, "key"), filepath.Join(dir, "a.sock")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "", "-f", key).
		CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	agent := exec.Command("ssh-agent", "-D", "-a", sock)
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { agent.Process.Kill(); agent.Wait() }()
	for i := 0; ; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if i == 100 {
			t.Fatal("ssh-agent made no socket")
		}
		time.Sleep(50 * time.Millisecond)
	}
	add := exec.Command("ssh-add", key)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("ssh-add: %v\n%s", err, out)
	}
	os.Remove(key)
	sign := func(env []string) ([]byte, error) {
		cmd := exec.Command("ssh-keygen", "-Y", "sign", "-n", "oas-person", "-f", key+".pub")
		cmd.Env, cmd.Stdin = env, strings.NewReader("a statement\n")
		return cmd.Output()
	}
	t.Setenv("SSH_AUTH_SOCK", sock)
	if out, err := sign(os.Environ()); err != nil || !bytes.Contains(out, []byte("BEGIN SSH SIGNATURE")) {
		t.Fatalf("ssh-keygen through the agent the environment names: %v\n%s", err, out)
	}
	if out, err := sign(keygenEnv(dir, "")); err == nil || bytes.Contains(out, []byte("BEGIN SSH SIGNATURE")) {
		t.Fatalf("ssh-keygen with keygenEnv's environment signed through the agent:\n%s", out)
	}
}
