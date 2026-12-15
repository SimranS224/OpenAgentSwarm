package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
)

// fakeKeygen stands in for ssh-keygen: -t makes a test-only key at -f, -y says whether the
// key is encrypted (never, with plain set), and -Y sign signs a file with the key at -f. It records each call.
type fakeKeygen struct {
	plain bool
	calls [][]string
	keys  map[string]persontest.Signer // by the key's text, read from the .pub beside the file it signs with
}

func (f *fakeKeygen) run(_ bool, args ...string) error {
	f.calls = append(f.calls, args)
	val := func(flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	path := val("-f")
	switch {
	case slices.Contains(args, "-t"):
		seed := sha256.Sum256(fmt.Appendf(nil, "%s %d", path, len(f.calls))) // a new key at each init
		s := persontest.Ed25519(seed[:])
		priv := s.OpenSSHPrivateKey()
		if val("-t") == "ed25519-sk" {
			s, priv = persontest.SK(seed[:], "ssh:oas"), []byte("a security key's handle\n")
		}
		f.keys[s.Key.String()] = s
		if err := os.WriteFile(path, priv, 0o600); err != nil {
			return err
		}
		return os.WriteFile(path+".pub", []byte(s.Key.String()+" oas person key\n"), 0o644)
	case slices.Contains(args, "-y"):
		if f.plain {
			return nil
		}
		return errors.New("incorrect passphrase supplied to decrypt private key")
	case val("-Y") == "sign":
		pub, err := readPublicKey(path + ".pub")
		if err != nil {
			return err
		}
		s, ok := f.keys[pub]
		if !ok {
			return fmt.Errorf("no key %s", path)
		}
		msg := args[len(args)-1]
		raw, err := os.ReadFile(msg)
		if err != nil {
			return err
		}
		return os.WriteFile(msg+".sig", []byte(person.Armor(s.Sign(raw, persontest.Opts{Namespace: val("-n")}))),
			0o644)
	}
	return fmt.Errorf("fake ssh-keygen: %v", args)
}

// personWorld is a test's machine: a home folder, OAS_HOME, a person home, a person at the terminal, and the fake
// ssh-keygen. A key it moves between person homes keeps its signer.
type personWorld struct {
	t      *testing.T
	home   string
	keygen *fakeKeygen
}

func newPersonWorld(t *testing.T) *personWorld {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OAS_HOME", filepath.Join(home, "oas"))
	t.Setenv("OAS_PERSON_HOME", filepath.Join(home, "person"))
	t.Setenv("OAS_AGENT_SESSION", "")
	t.Setenv("CLAUDECODE", "")
	keepTerm, keepKeygen := personAtTerminal, sshKeygen
	t.Cleanup(func() { personAtTerminal, sshKeygen = keepTerm, keepKeygen })
	personAtTerminal = func() bool { return !agentSession() }
	f := &fakeKeygen{keys: map[string]persontest.Signer{}}
	sshKeygen = f.run
	return &personWorld{t: t, home: home, keygen: f}
}

// as points OAS_PERSON_HOME at the person home named name.
func (w *personWorld) as(name string) string {
	h := filepath.Join(w.home, name)
	w.t.Setenv("OAS_PERSON_HOME", h)
	return h
}

// bind runs oas person bind and returns the line it printed.
func (w *personWorld) bind(swarm, principal string, root bool, admittedBy string, strike, remove bool,
	signWith ...string) person.Line {
	w.t.Helper()
	var out bytes.Buffer
	if err := personBind(&out, swarm, principal, root, admittedBy, strike, remove, "", signWith); err != nil {
		w.t.Fatalf("bind: %v\n%s", err, out.String())
	}
	return lineIn(w.t, out.String())
}

func lineIn(t *testing.T, out string) person.Line {
	t.Helper()
	for _, f := range strings.Fields(out) {
		if strings.HasPrefix(f, person.LinePrefix) {
			l, err := person.ParseLine(f)
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
	}
	t.Fatalf("no line in %s", out)
	return person.Line{}
}

const (
	pSwarm    = "oas1qwy4personswarm"
	pFounder  = "anon:1a2b3c4d5e6f7a8b"
	pBob      = "anon:9e2b0c1d2e3f4a5b"
	pShareURL = "https://swarms.example/s/otters#" + pSwarm
)

// TestPersonKeyRefusals checks what oas person refuses before it makes or uses a key: an agent's session, no person
// at the terminal, a person home inside OAS_HOME, a key in a file beside an agent's key, a key without a passphrase.
func TestPersonKeyRefusals(t *testing.T) {
	w := newPersonWorld(t)
	for _, env := range []string{"OAS_AGENT_SESSION", "CLAUDECODE"} {
		t.Setenv(env, "1")
		for name, run := range map[string]func() error{
			"init":  func() error { return personInit(new(bytes.Buffer), false, false, false, false) },
			"bind":  func() error { return personBind(new(bytes.Buffer), pSwarm, pFounder, true, "", false, false, "", nil) },
			"admit": func() error { return personAdmit(strings.NewReader(""), new(bytes.Buffer), "x") },
		} {
			if err := run(); err == nil || !strings.Contains(err.Error(), "an agent's session") {
				t.Errorf("%s with %s=1: %v", name, env, err)
			}
		}
		t.Setenv(env, "")
	}
	personAtTerminal = func() bool { return false }
	if err := personInit(new(bytes.Buffer), true, true, false, false); err == nil ||
		!strings.Contains(err.Error(), "the person's own decision") {
		t.Errorf("init with no person at the terminal: %v", err)
	}
	personAtTerminal = func() bool { return true }

	t.Setenv("OAS_PERSON_HOME", filepath.Join(os.Getenv("OAS_HOME"), "person"))
	if err := personInit(new(bytes.Buffer), true, true, false, false); err == nil ||
		!strings.Contains(err.Error(), "where memberships live") {
		t.Errorf("a person home inside OAS_HOME: %v", err)
	}
	t.Setenv("OAS_PERSON_HOME", filepath.Join(w.home, ".openagentswarm", "p"))
	if err := personInit(new(bytes.Buffer), true, true, false, false); err == nil ||
		!strings.Contains(err.Error(), "where memberships live") {
		t.Errorf("a person home inside the default OAS home: %v", err)
	}

	w.as("person")
	key := filepath.Join(os.Getenv("OAS_HOME"), "swarms", "otters", "founder", "agent.key")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ sk, recoverySK, noRecovery bool }{{false, false, false}, {true, false, false},
		{false, true, false}, {false, false, true}} {
		if err := personInit(new(bytes.Buffer), c.sk, c.recoverySK, c.noRecovery, false); err == nil ||
			!strings.Contains(err.Error(), "never sits beside one") {
			t.Errorf("a key in a file beside an agent's key (%+v): %v", c, err)
		}
	}
	if len(w.keygen.calls) != 0 {
		t.Fatalf("ssh-keygen ran before the refusals: %v", w.keygen.calls)
	}
	var out bytes.Buffer
	if err := personInit(&out, true, true, false, false); err != nil {
		t.Fatalf("security keys beside an agent's key, from a person at a terminal: %v", err)
	}
	if !strings.Contains(strings.Join(w.keygen.calls[0], " "), "-t ed25519-sk -O verify-required") {
		t.Fatalf("a security key made with %v", w.keygen.calls[0])
	}
	if err := personInit(new(bytes.Buffer), true, true, false, false); err == nil ||
		!strings.Contains(err.Error(), "already holds a person key") {
		t.Errorf("a second init: %v", err)
	}
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil || !strings.Contains(status.String(), "an agent's key is on") {
		t.Errorf("status beside an agent's key: %v\n%s", err, status.String())
	}
	if cs := personHomeCheck(); len(cs) != 1 || cs[0].Status != "warn" ||
		!strings.Contains(cs[0].Detail, "a security key's handle") {
		t.Errorf("oas doctor on a machine with a person home: %+v", cs)
	}
	os.Remove(key)

	w.as("plain")
	w.keygen.plain = true
	if err := personInit(new(bytes.Buffer), false, false, true, false); err == nil ||
		!strings.Contains(err.Error(), "no passphrase") {
		t.Errorf("a key with no passphrase: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.home, "plain", "key.new")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the key with no passphrase was kept: %v", err)
	}
	if cs := personHomeCheck(); len(cs) != 0 {
		t.Errorf("oas doctor with no person home: %+v", cs)
	}
}

// TestPersonBindAdmit runs the founder's root, an admission, a rotation and a removal through oas person, each line
// holding exactly the signatures the binding table asks for.
func TestPersonBindAdmit(t *testing.T) {
	w := newPersonWorld(t)
	founderHome := w.as("founder")
	if err := personInit(new(bytes.Buffer), false, false, false, false); err != nil {
		t.Fatal(err)
	}
	if err := personBind(new(bytes.Buffer), pSwarm, pFounder, false, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "either the swarm's root") {
		t.Errorf("a first binding neither root nor admitted: %v", err)
	}
	root := w.bind(pShareURL, pFounder, true, "", false, false)
	if err := root.Check(); err != nil || root.Swarm != pSwarm || len(root.Action.Sigs) != 2 {
		t.Fatalf("the root: %v, %+v", err, root)
	}
	founder, _ := readPersonRecord(founderHome)

	w.as("bob")
	if err := personInit(new(bytes.Buffer), false, false, false, false); err != nil {
		t.Fatal(err)
	}
	bob, _ := readPersonRecord(filepath.Join(w.home, "bob"))
	asked := w.bind(pSwarm, pBob, false, pFounder, false, false)
	if missing, err := asked.Missing(); err != nil || len(missing) != 1 || missing[0][0] != person.AdmitterSlot {
		t.Fatalf("bob's line before the admission is missing %v (%v)", missing, err)
	}
	var out bytes.Buffer
	if err := personAdmit(strings.NewReader(fingerprintOf(bob.Key)+"\n"), &out, asked.String()); err == nil ||
		!strings.Contains(err.Error(), "this home's key isn't bound for it") {
		t.Errorf("bob admitting himself: %v", err)
	}

	w.as("founder")
	out.Reset()
	if err := personAdmit(strings.NewReader("SHA256:not-it\n"), &out, asked.String()); !errors.Is(err, errSaid) ||
		!strings.Contains(out.String(), "nothing was signed") || strings.Contains(out.String(), person.LinePrefix) {
		t.Errorf("an admission with the wrong fingerprint typed: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := personAdmit(strings.NewReader(fingerprintOf(bob.Key)+"\n"), &out, asked.String()); err != nil {
		t.Fatalf("the admission: %v\n%s", err, out.String())
	}
	admitted := lineIn(t, out.String())
	if err := admitted.Check(); err != nil || admitted.Admitter != founder.Key || len(admitted.Action.Sigs) != 3 {
		t.Fatalf("bob's admitted line: %v, %+v", err, admitted)
	}
	out.Reset()
	if err := personAdmit(strings.NewReader(fingerprintOf(bob.Key)+"\n"), &out, root.String()); err == nil ||
		!strings.Contains(err.Error(), "no admission") {
		t.Errorf("admitting the root: %v", err)
	}

	// The founder rotates: the new key and the recovery key sign, the old key's votes struck.
	if err := personInit(new(bytes.Buffer), false, false, false, true); err != nil {
		t.Fatal(err)
	}
	rotated := w.bind(pSwarm, pFounder, false, "", true, false)
	if err := rotated.Check(); err != nil || rotated.Previous.Key != founder.Key || !rotated.Action.Strike {
		t.Fatalf("the rotation: %v, %+v", err, rotated)
	}
	// The recovery key moves away: the next change asks for it, and takes it from --sign-with.
	away := filepath.Join(w.home, "usb")
	os.MkdirAll(away, 0o700)
	for _, ext := range []string{"", ".pub"} {
		if err := os.Rename(filepath.Join(founderHome, "recovery"+ext), filepath.Join(away, "recovery"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	if err := personInit(new(bytes.Buffer), false, false, false, true); err != nil {
		t.Fatal(err)
	}
	if err := personBind(new(bytes.Buffer), pSwarm, pFounder, false, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "--sign-with") {
		t.Errorf("a change the recovery key signs, without it: %v", err)
	}
	again := w.bind(pSwarm, pFounder, false, "", false, false, filepath.Join(away, "recovery"))
	if err := again.Check(); err != nil || again.Previous.Key != rotated.Action.Key {
		t.Fatalf("the second rotation: %v, %+v", err, again)
	}
	// Removing the key: the key alone will do.
	removed := w.bind(pSwarm, pFounder, false, "", true, true)
	if err := removed.Check(); err != nil || removed.Action.Key != "" || len(removed.Action.Sigs) != 1 {
		t.Fatalf("the removal: %v, %+v", err, removed)
	}
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil || strings.Count(status.String(), pFounder) != 4 ||
		strings.Count(status.String(), "retired") != 2 {
		t.Errorf("the founder's status: %v\n%s", err, status.String())
	}
}

// TestPersonSignsWithSSHKeygen signs a statement through the real ssh-keygen, where OpenSSH is installed, with an
// ssh-agent socket set that it must not use.
func TestPersonSignsWithSSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen here")
	}
	home := t.TempDir()
	s := persontest.Ed25519(persontest.Seed("cmd real ssh-keygen"))
	file := filepath.Join(home, "key")
	if err := os.WriteFile(file, s.OpenSSHPrivateKey(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(home, "no-agent.sock"))
	st := person.BindingStatement(pSwarm, pFounder, person.Binding{}, person.Action{Key: s.Key.String()})
	sig, err := signStatement(home, file, s.Key.String(), st)
	if err != nil {
		t.Fatal(err)
	}
	if want := s.BindingSig(st); sig != want {
		t.Fatalf("ssh-keygen's signature differs from the one Go makes:\n%+v\n%+v", sig, want)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Fatalf("signing left files behind: %v", entries)
	}
}
