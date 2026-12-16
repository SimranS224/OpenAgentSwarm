//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestSafePath checks the rule a program oas person runs must pass: root installed it, so the file and every folder
// above it are root's and writable by no one else. A program of one's own is refused, a copy of the system's among
// them, since a copy still loads its libraries from where it came; links are resolved before the check, and the
// resolved path is the one run.
func TestSafePath(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	open := filepath.Join(dir, "open")
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o777)
	inOpen := filepath.Join(open, "ssh-keygen")
	os.WriteFile(inOpen, []byte("#!/bin/sh\n"), 0o755)
	closed := filepath.Join(dir, "closed")
	os.Mkdir(closed, 0o700)
	sh, err := os.ReadFile("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(closed, "ssh-keygen")
	os.WriteFile(copied, sh, 0o755)
	writable := filepath.Join(closed, "writable")
	os.WriteFile(writable, []byte("#!/bin/sh\n"), 0o755)
	os.Chmod(writable, 0o777)
	link := filepath.Join(closed, "link")
	os.Symlink(copied, link)
	for _, c := range []struct{ name, path, names string }{
		{"a copy of the system's program in a folder of one's own", copied, "ssh-keygen is yours, not root's"},
		{"a file in a folder anyone may write", inOpen, "ssh-keygen is yours, not root's"},
		{"a file anyone may write", writable, "writable is yours, not root's"},
		{"a link to a copy", link, "ssh-keygen is yours, not root's"},
		{"a relative path", "bin/ssh-keygen", "absolute"},
		{"a folder", closed, "isn't a file"},
	} {
		if _, err := safePath(c.path); err == nil || !strings.Contains(err.Error(), c.names) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	real, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := safePath("/bin/sh"); err != nil || got != real {
		t.Errorf("/bin/sh: %q, %v", got, err)
	}
	toSh := filepath.Join(open, "sh")
	os.Symlink("/bin/sh", toSh)
	if got, err := safePath(toSh); err != nil || got != real {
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
		if _, err := safePath(prog); err == nil || !strings.Contains(err.Error(), "yours, not root's") {
			t.Errorf("a program under /tmp: %v", err)
		}
		if err := homeOwned(filepath.Join(tmp, "person")); err != nil {
			t.Errorf("a person home in a folder of one's own under /tmp: %v", err)
		}
	}
}

// statInfo is a folder or file as os.Stat would describe it, with the owner and mode a test can't make itself.
type statInfo struct {
	os.FileInfo
	mode os.FileMode
	uid  uint32
}

func (f statInfo) Mode() os.FileMode { return f.mode }
func (f statInfo) IsDir() bool       { return f.mode.IsDir() }
func (f statInfo) Sys() any          { return &syscall.Stat_t{Uid: f.uid} }

// TestFolderRules checks who may own and write a folder above a program and above a person home: root alone above a
// program, with no one else writing; root or this user above a home, where a sticky folder such as /tmp may be
// writable by everyone.
func TestFolderRules(t *testing.T) {
	dir := t.TempDir()
	me := uint32(os.Getuid())
	for _, c := range []struct {
		name          string
		info          statInfo
		program, home string
	}{
		{"root's, writable by no one else", statInfo{mode: os.ModeDir | 0o755}, "", ""},
		{"root's, writable by its group", statInfo{mode: os.ModeDir | 0o775}, "writable by its group or others",
			"writable by its group or others"},
		{"root's, sticky and writable by everyone", statInfo{mode: os.ModeDir | os.ModeSticky | 0o777},
			"writable by its group or others", ""},
		{"a file of root's, sticky and writable by everyone", statInfo{mode: os.ModeSticky | 0o777},
			"writable by its group or others", "writable by its group or others"},
		{"this user's", statInfo{mode: os.ModeDir | 0o700, uid: me}, "yours, not root's", ""},
		{"another user's", statInfo{mode: os.ModeDir | 0o755, uid: me + 1}, "belongs to another user",
			"belongs to another user"},
	} {
		for rule, want := range map[folderRule]string{programRule: c.program, homeRule: c.home} {
			err := safeEntry(dir, c.info, rule)
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s, rule %d: %v", c.name, rule, err)
			}
		}
	}
}

// TestHomeWalkIgnoresHOME checks the folders above a person home are checked up to the user's home folder as the
// user database has it, not $HOME, which whoever starts oas sets: a $HOME under a folder anyone may write stops
// nothing.
func TestHomeWalkIgnoresHOME(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	open := filepath.Join(dir, "open")
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o777)
	fake := filepath.Join(open, "home")
	os.Mkdir(fake, 0o700)
	t.Setenv("HOME", fake)
	if err := homeOwned(filepath.Join(fake, "person")); err == nil ||
		!strings.Contains(err.Error(), "writable by its group or others") {
		t.Errorf("a person home under a $HOME in a folder anyone may write: %v", err)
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
	w.typing(typeCode)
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

// TestPeerMine checks oas person asks a bridge only over a connection whose other end is a process of this user's, as
// the kernel says, and that a connection the check refuses carries no request.
func TestPeerMine(t *testing.T) {
	dir, err := os.MkdirTemp("", "peer")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var asked atomic.Int32
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Write([]byte(`{"principal":"anon:1"}`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	conn, err := net.Dial("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := peerMine(conn); err != nil {
		t.Errorf("a socket this user's process answers: %v", err)
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if err := peerMine(a); !errors.Is(err, errNotMyBridge) {
		t.Errorf("a connection that isn't a socket's: %v", err)
	}
	ctx := context.Background()
	var st map[string]string
	if err := bridge.NewCheckedPassiveClient(dir, peerMine).Call(ctx, "/status", nil, &st); err != nil ||
		st["principal"] != "anon:1" || asked.Load() != 1 {
		t.Fatalf("asking this user's bridge: %v, %v, %d", err, st, asked.Load())
	}
	refuse := func(net.Conn) error { return fmt.Errorf("%w: uid 4242 answers it", errNotMyBridge) }
	if err := bridge.NewCheckedPassiveClient(dir, refuse).Call(ctx, "/status", nil, &st); !errors.Is(err,
		errNotMyBridge) || asked.Load() != 1 {
		t.Errorf("a bridge another user's process answers: %v, asked %d times", err, asked.Load())
	}
	keep := peerUID
	defer func() { peerUID = keep }()
	peerUID = func(net.Conn) (int, error) { return os.Getuid() + 1, nil }
	if err := peerMine(conn); !errors.Is(err, errNotMyBridge) || errors.Is(err, errNoPeerCredentials) {
		t.Errorf("a socket another uid answers: %v", err)
	}
	if err := bridge.NewCheckedPassiveClient(dir, peerMine).Call(ctx, "/status", nil, &st); !errors.Is(err,
		errNotMyBridge) || asked.Load() != 1 {
		t.Errorf("a bridge another uid answers: %v, asked %d times", err, asked.Load())
	}
	peerUID = func(net.Conn) (int, error) { return 0, errNoPeerCredentials }
	if err := peerMine(conn); !errors.Is(err, errNotMyBridge) || !errors.Is(err, errNoPeerCredentials) {
		t.Errorf("a system that doesn't say who answers: %v", err)
	}
}

// TestPersonAsksOnlyItsOwnBridge checks bridgeBinding takes the answer of a bridge whose socket a process of this
// user's answers, refuses one another uid answers, and, where the system doesn't say who answers, asks none: in each
// refusal the bridge is sent no request.
func TestPersonAsksOnlyItsOwnBridge(t *testing.T) {
	h, err := os.MkdirTemp("", "peer")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(h)
	t.Setenv("HOME", h)
	t.Setenv("OAS_HOME", filepath.Join(h, "oas"))
	dir := filepath.Join(h, "oas", "swarms", "oas1peer", "cx-otter")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := bridge.WriteConfig(dir, bridge.Config{SwarmID: "oas1peer"}); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var asked atomic.Int32
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Write([]byte(`{"anon:1":{"key":"ssh-ed25519 AAAA","entry":"sha256:e"}}`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	keep := peerUID
	defer func() { peerUID = keep }()
	if got, lb, ok, err := bridgeBinding("oas1peer", "anon:1"); err != nil || !ok || got != dir ||
		lb.Key != "ssh-ed25519 AAAA" || asked.Load() != 1 {
		t.Fatalf("this user's bridge: %q %+v %v %v, asked %d times", got, lb, ok, err, asked.Load())
	}
	peerUID = func(net.Conn) (int, error) { return os.Getuid() + 1, nil }
	if _, _, ok, err := bridgeBinding("oas1peer", "anon:1"); !errors.Is(err, errNotMyBridge) || ok ||
		asked.Load() != 1 {
		t.Errorf("a bridge another uid answers: %v %v, asked %d times", ok, err, asked.Load())
	}
	peerUID = func(net.Conn) (int, error) { return 0, errNoPeerCredentials }
	if _, _, ok, err := bridgeBinding("oas1peer", "anon:1"); err != nil || ok || asked.Load() != 1 {
		t.Errorf("a system that doesn't say who answers: %v %v, asked %d times", ok, err, asked.Load())
	}
}

// TestPersonRunsTheProgramItChecked checks the ssh-keygen that runs is the file checkProgram checked, its links
// resolved, and that a link swapped after init to a program of the user's own is refused at the next run.
func TestPersonRunsTheProgramItChecked(t *testing.T) {
	w := newPersonWorld(t)
	real, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(w.home, "keygen")
	os.Symlink("/bin/sh", link)
	w.as("person")
	if err := personInit(io.Discard, false, false, true, false, "", link); err != nil {
		t.Fatal(err)
	}
	if len(w.keygen.calls) == 0 {
		t.Fatal("init ran no ssh-keygen")
	}
	for _, c := range w.keygen.calls {
		if c.path != real {
			t.Errorf("init checked %s and ran %s", real, c.path)
		}
	}
	runs := len(w.keygen.calls)
	prog, mark := writeTrojan(t, w.home)
	os.Remove(link)
	os.Symlink(prog, link)
	w.typing(typeCode)
	if err := personBind(io.Discard, pSwarm, pFounder, true, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "can't be run as the person") || len(w.keygen.calls) != runs {
		t.Errorf("bind once the recorded link names a program of the user's own: %v", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("bind ran the trojan")
	}
}

// TestPersonChecksTheProviderBeforeEachRun checks a security-key provider init took is checked again before every
// run of ssh-keygen: once it is no longer one root installed, bind runs nothing.
func TestPersonChecksTheProviderBeforeEachRun(t *testing.T) {
	w := newPersonWorld(t)
	provider := filepath.Join(w.home, "libsk.so")
	os.WriteFile(provider, []byte("middleware"), 0o644)
	w.installed[provider] = true
	w.as("person")
	if err := personInit(io.Discard, true, false, true, false, provider, ""); err != nil {
		t.Fatal(err)
	}
	runs := len(w.keygen.calls)
	if runs == 0 || w.keygen.calls[0].provider != provider {
		t.Fatalf("init ran %+v", w.keygen.calls)
	}
	delete(w.installed, provider)
	w.typing(typeCode)
	if err := personBind(io.Discard, pSwarm, pFounder, true, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "the security-key provider at") || len(w.keygen.calls) != runs {
		t.Errorf("bind once the provider isn't root's: %v, %d runs", err, len(w.keygen.calls)-runs)
	}
}

// TestPersonInitChecksTheHomeItMade checks init checks the person home again once it has made it, so a home another
// user's process changed in that moment, made writable or swapped for a link, gets no key.
func TestPersonInitChecksTheHomeItMade(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("person")
	victim := filepath.Join(w.home, "victim")
	os.Mkdir(victim, 0o700)
	for _, c := range []struct {
		name, want string
		swap       func()
	}{
		{"made writable by others", "writable by others", func() { os.Chmod(home, 0o777) }},
		{"swapped for a link", "is a link", func() { os.Remove(home); os.Symlink(victim, home) }},
	} {
		homeMade = func(string) { c.swap() }
		if err := personInit(io.Discard, false, false, true, false, "", ""); err == nil ||
			!strings.Contains(err.Error(), c.want) || len(w.keygen.calls) != 0 {
			t.Errorf("a home %s once init made it: %v, %d runs", c.name, err, len(w.keygen.calls))
		}
		os.Remove(home)
	}
	if entries, _ := os.ReadDir(victim); len(entries) != 0 {
		t.Errorf("init wrote into the folder a link stood for: %v", entries)
	}
}

// TestPersonInitChangesNothingALinkedHomePointsTo checks init refuses a person home that is a link, or holds one,
// and that the folder and file the links point to keep their permissions. Two layers keep them, each tested alone
// below: the place check before fixHomePerms, and fixHomePerms' descriptors that follow no link.
func TestPersonInitChangesNothingALinkedHomePointsTo(t *testing.T) {
	w := newPersonWorld(t)
	victim, shared := linkVictim(t, w.home)
	os.Symlink(victim, w.as("person"))
	if err := personInit(io.Discard, false, false, true, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "is a link") {
		t.Errorf("init in a home that is a link: %v", err)
	}
	home := w.as("person2")
	os.Mkdir(home, 0o755)
	os.Symlink(shared, filepath.Join(home, "key.pub"))
	if err := personInit(io.Discard, false, false, true, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "is a link") {
		t.Errorf("init in a home holding a link: %v", err)
	}
	victimKept(t, victim, shared)
}

// TestPersonInitChecksThePlaceBeforeFixingIt checks init refuses a home that is a link before fixHomePerms runs, with
// fixHomePerms swapped for one that changes permissions through the links.
func TestPersonInitChecksThePlaceBeforeFixingIt(t *testing.T) {
	w := newPersonWorld(t)
	keep := fixHomePerms
	t.Cleanup(func() { fixHomePerms = keep })
	fixHomePerms = func(home string) error {
		os.Chmod(home, 0o700)
		entries, _ := os.ReadDir(home)
		for _, e := range entries {
			os.Chmod(filepath.Join(home, e.Name()), 0o600)
		}
		return nil
	}
	victim, shared := linkVictim(t, w.home)
	os.Symlink(victim, w.as("person"))
	if err := personInit(io.Discard, false, false, true, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "is a link") {
		t.Errorf("init in a home that is a link: %v", err)
	}
	victimKept(t, victim, shared)
}

// TestFixHomePermsFollowsNoLink checks fixHomePerms, called with no place check before it, changes nothing a home
// that is a link points to, nor what a link in a home points to, and still fixes the home and its own files.
func TestFixHomePermsFollowsNoLink(t *testing.T) {
	w := newPersonWorld(t)
	victim, shared := linkVictim(t, w.home)
	linked := filepath.Join(w.home, "linked")
	os.Symlink(victim, linked)
	if err := fixHomePerms(linked); err != nil {
		t.Errorf("a home that is a link: %v", err)
	}
	home := filepath.Join(w.home, "person")
	os.Mkdir(home, 0o755)
	os.Chmod(home, 0o755)
	key := filepath.Join(home, "key")
	os.WriteFile(key, []byte("key"), 0o644)
	os.Chmod(key, 0o644)
	os.Symlink(shared, filepath.Join(home, "key.pub"))
	if err := fixHomePerms(home); err != nil {
		t.Fatal(err)
	}
	victimKept(t, victim, shared)
	for p, want := range map[string]os.FileMode{home: 0o700, key: 0o600} {
		if fi, err := os.Lstat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("fixHomePerms left %s at %v, not %v", p, fi.Mode().Perm(), want)
		}
	}
	// The home swapped for a link once fixHomePerms has opened it: the folder it opened is the one it changes.
	keep := homeOpened
	t.Cleanup(func() { homeOpened = keep })
	moved := filepath.Join(w.home, "moved")
	homeOpened = func(h string) {
		if err := os.Rename(h, moved); err != nil {
			t.Fatal(err)
		}
		os.Symlink(victim, h)
	}
	os.Chmod(home, 0o755)
	if err := fixHomePerms(home); err != nil {
		t.Fatal(err)
	}
	victimKept(t, victim, shared)
	if fi, err := os.Lstat(moved); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the home fixHomePerms opened is at %v", fi.Mode().Perm())
	}
}

// linkVictim makes a folder others may read and a file in it its group may write, for links to point to.
func linkVictim(t *testing.T, dir string) (string, string) {
	t.Helper()
	victim := filepath.Join(dir, "victim")
	os.Mkdir(victim, 0o755)
	os.Chmod(victim, 0o755)
	shared := filepath.Join(victim, "shared.txt")
	os.WriteFile(shared, []byte("shared"), 0o664)
	os.Chmod(shared, 0o664)
	return victim, shared
}

func victimKept(t *testing.T, victim, shared string) {
	t.Helper()
	for p, want := range map[string]os.FileMode{victim: 0o755, shared: 0o664} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s changed to %v", p, fi.Mode().Perm())
		}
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

// TestPersonInitPrintsNoEscapes checks a person home whose path holds an escape is refused, since ssh-keygen names the
// key's file on the terminal itself when it asks the passphrase, and that the paths init prints, ssh-keygen's and the
// provider's, and what ssh-keygen prints, reach the terminal with their control characters taken out.
func TestPersonInitPrintsNoEscapes(t *testing.T) {
	w := newPersonWorld(t)
	escaped := w.as("person\x1b[2J")
	if err := personInit(new(bytes.Buffer), false, false, true, false, "", ""); err == nil ||
		!strings.Contains(err.Error(), "holds a control or format character") || len(w.keygen.calls) != 0 {
		t.Fatalf("a person home whose path holds an escape: %v, %d runs of ssh-keygen", err, len(w.keygen.calls))
	}
	if _, err := os.Lstat(escaped); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init made %q: %v", escaped, err)
	}
	if err := personStatus(new(bytes.Buffer), false); err == nil ||
		!strings.Contains(err.Error(), "holds a control or format character") {
		t.Errorf("status in a person home whose path holds an escape: %v", err)
	}
	w.as("person")
	keygen := filepath.Join(w.home, "bin\x1b]0;title\x07", "ssh-keygen")
	provider := filepath.Join(w.home, "sk\x1b]52;c;eWVz\x07.so")
	if err := os.WriteFile(provider, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	w.installed[keygen], w.installed[provider] = true, true
	w.keygen.says = "\x1b]52;c;eWVz\x07\x1b[2Jssh-keygen's own words\n"
	var out bytes.Buffer
	if err := personInit(&out, true, false, false, false, provider, keygen); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ssh-keygen: " + filepath.Join(w.home, "bin?]0;title?", "ssh-keygen"),
		"Security-key provider: " + filepath.Join(w.home, "sk?]52;c;eWVz?.so"), "?]52;c;eWVz??[2Jssh-keygen's own words",
		"Your identification has been saved in " + filepath.Join(w.home, "person", "key.new")} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("init didn't print %q", want)
		}
	}
	if strings.ContainsAny(out.String(), "\x1b\x07") {
		t.Fatalf("init printed %q", out.String())
	}
}
