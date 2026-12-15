package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
)

// fakeKeygen stands in for ssh-keygen: -t makes a test-only key at -f, -y says whether the key is encrypted (never,
// with plain set), and -Y sign signs its stdin with the key at -f. It records each call.
type fakeKeygen struct {
	plain bool
	calls []keygenCall
	keys  map[string]persontest.Signer // by the key's text, read from the .pub beside the file it signs with
}

func (f *fakeKeygen) run(c keygenCall) ([]byte, error) {
	f.calls = append(f.calls, c)
	args := c.args
	val := func(flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	path := val("-f")
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("fake ssh-keygen: -f %s isn't absolute", path)
	}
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
			return nil, err
		}
		return nil, os.WriteFile(path+".pub", []byte(s.Key.String()+" oas person key\n"), 0o644)
	case slices.Contains(args, "-y"):
		if f.plain {
			return nil, nil
		}
		return nil, errors.New("incorrect passphrase supplied to decrypt private key")
	case val("-Y") == "sign":
		pub, err := readPublicKey(path + ".pub")
		if err != nil {
			return nil, err
		}
		s, ok := f.keys[pub]
		if !ok {
			return nil, fmt.Errorf("no key %s", path)
		}
		if c.stdin == nil || len(args) != 6 {
			return nil, fmt.Errorf("fake ssh-keygen: sign takes the statement on stdin and no file: %v", args)
		}
		return []byte(person.Armor(s.Sign(c.stdin, persontest.Opts{Namespace: val("-n")}))), nil
	}
	return nil, fmt.Errorf("fake ssh-keygen: %v", args)
}

func (f *fakeKeygen) signs() int {
	n := 0
	for _, c := range f.calls {
		if slices.Contains(c.args, "-Y") {
			n++
		}
	}
	return n
}

const fakeKeygenPath = "/opt/fake/bin/ssh-keygen"

// personWorld is a test's machine: a home folder, OAS_HOME, a person home, a person at the terminal, the fake
// ssh-keygen, and the swarm's log as a bridge on the machine would read it, when one answers. A key it moves between
// person homes keeps its signer.
type personWorld struct {
	t         *testing.T
	home      string
	keygen    *fakeKeygen
	reachable bool                            // a bridge on this machine answers
	log       map[string]bridge.LoggedBinding // by swarm and principal
}

func newPersonWorld(t *testing.T) *personWorld {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OAS_HOME", filepath.Join(home, "oas"))
	t.Setenv("OAS_PERSON_HOME", filepath.Join(home, "person"))
	t.Setenv("OAS_AGENT_SESSION", "")
	t.Setenv("CLAUDECODE", "")
	keepTerm, keepKeygen, keepLook, keepLogged := personAtTerminal, sshKeygen, lookSSHKeygen, loggedBinding
	t.Cleanup(func() {
		personAtTerminal, sshKeygen, lookSSHKeygen, loggedBinding = keepTerm, keepKeygen, keepLook, keepLogged
	})
	personAtTerminal = func() bool { return !agentSession() }
	w := &personWorld{t: t, home: home, keygen: &fakeKeygen{keys: map[string]persontest.Signer{}},
		log: map[string]bridge.LoggedBinding{}}
	sshKeygen = w.keygen.run
	lookSSHKeygen = func() (string, error) { return fakeKeygenPath, nil }
	loggedBinding = func(swarm, principal string) (bridge.LoggedBinding, bool) {
		return w.log[swarm+" "+principal], w.reachable
	}
	return w
}

// attach logs l's binding, as oas person attach and the swarm would.
func (w *personWorld) attach(l person.Line) {
	w.log[l.Swarm+" "+l.Principal] = bridge.LoggedBinding{Key: l.Action.Key, Recovery: l.Action.Recovery,
		Entry: "sha256:" + strings.Repeat("e", 64)}
}

// as points OAS_PERSON_HOME at the person home named name.
func (w *personWorld) as(name string) string {
	h := filepath.Join(w.home, name)
	w.t.Setenv("OAS_PERSON_HOME", h)
	return h
}

// bind runs oas person bind, the person typing yes, and returns the line it printed.
func (w *personWorld) bind(swarm, principal string, root bool, admittedBy string, strike, remove bool,
	signWith ...string) person.Line {
	w.t.Helper()
	return w.bindPrevious(swarm, principal, root, admittedBy, strike, remove, "", signWith...)
}

func (w *personWorld) bindPrevious(swarm, principal string, root bool, admittedBy string, strike, remove bool,
	previous string, signWith ...string) person.Line {
	w.t.Helper()
	var out bytes.Buffer
	if err := personBind(strings.NewReader("yes\n"), &out, swarm, principal, root, admittedBy, strike, remove,
		previous, signWith); err != nil {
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
// at the terminal, a person home inside OAS_HOME or holding it, by any name, a key in a file beside an agent's key, a
// key without a passphrase.
func TestPersonKeyRefusals(t *testing.T) {
	w := newPersonWorld(t)
	for _, env := range []string{"OAS_AGENT_SESSION", "CLAUDECODE"} {
		t.Setenv(env, "1")
		for name, run := range map[string]func() error{
			"init": func() error { return personInit(new(bytes.Buffer), false, false, false, false, "") },
			"bind": func() error {
				return personBind(strings.NewReader("yes\n"), new(bytes.Buffer), pSwarm, pFounder, true, "", false,
					false, "", nil)
			},
			"admit": func() error { return personAdmit(strings.NewReader(""), new(bytes.Buffer), "x") },
		} {
			if err := run(); err == nil || !strings.Contains(err.Error(), "an agent's session") {
				t.Errorf("%s with %s=1: %v", name, env, err)
			}
		}
		t.Setenv(env, "")
	}
	personAtTerminal = func() bool { return false }
	if err := personInit(new(bytes.Buffer), true, true, false, false, ""); err == nil ||
		!strings.Contains(err.Error(), "the person's own decision") {
		t.Errorf("init with no person at the terminal: %v", err)
	}
	personAtTerminal = func() bool { return true }

	oasHome := os.Getenv("OAS_HOME")
	if err := os.MkdirAll(oasHome, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(w.home, "elsewhere")
	if err := os.Symlink(oasHome, link); err != nil {
		t.Fatal(err)
	}
	homes := []string{filepath.Join(oasHome, "person"), filepath.Join(w.home, ".openagentswarm", "p"),
		filepath.Join(link, "person"), w.home}
	if namesFold {
		homes = append(homes, filepath.Join(filepath.Dir(oasHome), strings.ToUpper(filepath.Base(oasHome)), "p"))
	}
	for _, h := range homes {
		t.Setenv("OAS_PERSON_HOME", h)
		for name, run := range map[string]func() error{
			"init": func() error { return personInit(new(bytes.Buffer), true, true, false, false, "") },
			"bind": func() error {
				return personBind(strings.NewReader("yes\n"), new(bytes.Buffer), pSwarm, pFounder, true, "", false,
					false, "", nil)
			},
			"status": func() error { return personStatus(new(bytes.Buffer), false) },
		} {
			if err := run(); err == nil || !strings.Contains(err.Error(), "where memberships live") {
				t.Errorf("%s with the person home %s: %v", name, h, err)
			}
		}
	}

	w.as("person")
	key := filepath.Join(oasHome, "swarms", "otters", "founder", "agent.key")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ sk, recoverySK, noRecovery bool }{{false, false, false}, {true, false, false},
		{false, true, false}, {false, false, true}} {
		if err := personInit(new(bytes.Buffer), c.sk, c.recoverySK, c.noRecovery, false, ""); err == nil ||
			!strings.Contains(err.Error(), "never sits beside one") {
			t.Errorf("a key in a file beside an agent's key (%+v): %v", c, err)
		}
	}
	for _, p := range []string{"lib/sk.so", filepath.Join(w.home, "no-such-provider.so")} {
		if err := personInit(new(bytes.Buffer), true, true, false, false, p); err == nil ||
			!strings.Contains(err.Error(), "--sk-provider takes the absolute path") {
			t.Errorf("--sk-provider %s: %v", p, err)
		}
	}
	if len(w.keygen.calls) != 0 {
		t.Fatalf("ssh-keygen ran before the refusals: %v", w.keygen.calls)
	}
	provider := filepath.Join(w.home, "libsk.so")
	if err := os.WriteFile(provider, []byte("middleware"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := personInit(&out, true, true, false, false, provider); err != nil {
		t.Fatalf("security keys beside an agent's key, from a person at a terminal: %v", err)
	}
	if c := w.keygen.calls[0]; !strings.Contains(strings.Join(c.args, " "), "-t ed25519-sk -O verify-required") ||
		!slices.Contains(c.args, "-w") || c.path != fakeKeygenPath || c.provider != provider ||
		!strings.Contains(out.String(), "ssh-keygen: "+fakeKeygenPath) || !strings.Contains(out.String(), provider) {
		t.Fatalf("a security key made with %+v:\n%s", c, out.String())
	}
	if err := personInit(new(bytes.Buffer), true, true, false, false, ""); err == nil ||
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
	if err := personInit(new(bytes.Buffer), false, false, true, false, ""); err == nil ||
		!strings.Contains(err.Error(), "no passphrase") {
		t.Errorf("a key with no passphrase: %v", err)
	}
	if files := keyFiles(filepath.Join(w.home, "plain")); len(files) != 0 {
		t.Errorf("the key with no passphrase was kept: %v", files)
	}
	if cs := personHomeCheck(); len(cs) != 0 {
		t.Errorf("oas doctor with no person home: %+v", cs)
	}
	w.keygen.plain = false
	if err := personInit(new(bytes.Buffer), false, false, false, false, ""); err != nil {
		t.Fatalf("init after the refusal: %v", err)
	}
	for _, c := range w.keygen.calls {
		if slices.Contains(c.args, "-t") && !slices.Contains(c.args, "ed25519-sk") &&
			!strings.Contains(strings.Join(c.args, " "), "-a 100") {
			t.Errorf("a key in a file made with %v, not 100 rounds", c.args)
		}
	}
}

// TestPersonInitKeepsKeys checks init never writes over a key: not when person.json doesn't read, not when it is
// gone, and not when --rotate would move a key onto a retired one.
func TestPersonInitKeepsKeys(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("person")
	if err := personInit(io.Discard, false, false, false, false, ""); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, f := range keyFiles(home) {
			raw, _ := os.ReadFile(filepath.Join(home, f))
			out[f] = string(raw)
		}
		return out
	}
	before := snapshot()
	if len(before) != 4 {
		t.Fatalf("the home's key files: %v", slices.Sorted(maps.Keys(before)))
	}
	rec, _ := os.ReadFile(filepath.Join(home, "person.json"))
	for _, c := range []struct {
		name, want string
		mend       func()
	}{
		{"person.json not JSON", "mend person.json",
			func() { os.WriteFile(filepath.Join(home, "person.json"), append(rec, ','), 0o600) }},
		{"person.json gone", "but no person.json", func() { os.Remove(filepath.Join(home, "person.json")) }},
	} {
		c.mend()
		var out bytes.Buffer
		if err := personInit(&out, false, false, false, false, ""); err == nil || !strings.Contains(err.Error(), c.want) ||
			!strings.Contains(err.Error(), "move "+home+" aside") {
			t.Errorf("%s: init says %v", c.name, err)
		}
		if after := snapshot(); !maps.Equal(after, before) {
			t.Errorf("%s: init changed the keys", c.name)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "person.json"), rec, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "retired-1"), []byte("a key someone kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := personInit(io.Discard, false, false, false, true, ""); err == nil ||
		!strings.Contains(err.Error(), "retired-1 is in the way") {
		t.Errorf("--rotate onto a retired key: %v", err)
	}
	os.Remove(filepath.Join(home, "retired-1"))
	if err := personInit(io.Discard, false, false, false, true, ""); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(home, "retired-1")); string(raw) != before["key"] {
		t.Errorf("--rotate didn't keep the old key as retired-1")
	}
	if raw, _ := os.ReadFile(filepath.Join(home, "recovery")); string(raw) != before["recovery"] {
		t.Errorf("--rotate changed the recovery key")
	}
}

// TestPersonBindAdmit runs the founder's root, an admission, a rotation and a removal through oas person, each line
// holding exactly the signatures the binding table asks for and replacing the binding the log holds, read through a
// bridge on the machine.
func TestPersonBindAdmit(t *testing.T) {
	w := newPersonWorld(t)
	w.reachable = true
	founderHome := w.as("founder")
	if err := personInit(new(bytes.Buffer), false, false, false, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := personBind(strings.NewReader("yes\n"), new(bytes.Buffer), pSwarm, pFounder, false, "", false, false,
		"", nil); err == nil || !strings.Contains(err.Error(), "either the swarm's root") {
		t.Errorf("a first binding neither root nor admitted: %v", err)
	}
	var out bytes.Buffer
	if err := personBind(strings.NewReader("no\n"), &out, pShareURL, pFounder, true, "", false, false, "",
		nil); !errors.Is(err, errSaid) || w.keygen.signs() != 0 {
		t.Fatalf("the root, the person typing no: %v\n%s", err, out.String())
	}
	founder, _ := readPersonRecord(founderHome)
	for _, want := range []string{"swarm        " + pSwarm, "principal    " + pFounder, fingerprintOf(founder.Key) +
		" (a key in a file), bound anew", "recovery     " + fingerprintOf(founder.Recovery), "admitted by  no one",
		"strike       no", "ssh-keygen   " + fakeKeygenPath, "signed by    " + fingerprintOf(founder.Recovery),
		"Nothing was signed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("bind's summary has no %q:\n%s", want, out.String())
		}
	}
	if len(founder.Bindings) != 0 {
		t.Fatalf("a binding the person didn't sign was recorded: %+v", founder.Bindings)
	}
	root := w.bind(pShareURL, pFounder, true, "", false, false)
	if err := root.Check(); err != nil || root.Swarm != pSwarm || len(root.Action.Sigs) != 2 {
		t.Fatalf("the root: %v, %+v", err, root)
	}
	w.attach(root)

	w.as("bob")
	if err := personInit(new(bytes.Buffer), false, false, false, false, ""); err != nil {
		t.Fatal(err)
	}
	bob, _ := readPersonRecord(filepath.Join(w.home, "bob"))
	asked := w.bind(pSwarm, pBob, false, pFounder, false, false)
	if missing, err := asked.Missing(); err != nil || len(missing) != 1 || missing[0][0] != person.AdmitterSlot {
		t.Fatalf("bob's line before the admission is missing %v (%v)", missing, err)
	}
	out.Reset()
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
	for _, want := range []string{"principal    " + pBob, "admitted by  " + pFounder, fingerprintOf(bob.Key) +
		" (a key in a file), bound anew", "ssh-keygen   " + fakeKeygenPath} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("admit's summary has no %q:\n%s", want, out.String())
		}
	}
	admitted := lineIn(t, out.String())
	if err := admitted.Check(); err != nil || admitted.Admitter != founder.Key || len(admitted.Action.Sigs) != 3 {
		t.Fatalf("bob's admitted line: %v, %+v", err, admitted)
	}
	w.attach(admitted)
	out.Reset()
	if err := personAdmit(strings.NewReader(fingerprintOf(bob.Key)+"\n"), &out, root.String()); err == nil ||
		!strings.Contains(err.Error(), "no admission") {
		t.Errorf("admitting the root: %v", err)
	}

	// The founder rotates: the new key and the recovery key sign, the old key's votes struck.
	if err := personInit(new(bytes.Buffer), false, false, false, true, ""); err != nil {
		t.Fatal(err)
	}
	rotated := w.bind(pSwarm, pFounder, false, "", true, false)
	if err := rotated.Check(); err != nil || rotated.Previous.Key != founder.Key || !rotated.Action.Strike {
		t.Fatalf("the rotation: %v, %+v", err, rotated)
	}
	w.attach(rotated)
	// The recovery key moves away: the next change asks for it, and takes it from --sign-with.
	away := filepath.Join(w.home, "usb")
	os.MkdirAll(away, 0o700)
	for _, ext := range []string{"", ".pub"} {
		if err := os.Rename(filepath.Join(founderHome, "recovery"+ext), filepath.Join(away, "recovery"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	if err := personInit(new(bytes.Buffer), false, false, false, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := personBind(strings.NewReader("yes\n"), new(bytes.Buffer), pSwarm, pFounder, false, "", false, false,
		"", nil); err == nil || !strings.Contains(err.Error(), "--sign-with") {
		t.Errorf("a change the recovery key signs, without it: %v", err)
	}
	again := w.bind(pSwarm, pFounder, false, "", false, false, filepath.Join(away, "recovery"))
	if err := again.Check(); err != nil || again.Previous.Key != rotated.Action.Key {
		t.Fatalf("the second rotation: %v, %+v", err, again)
	}
	w.attach(again)
	// Removing the key: the key alone will do.
	removed := w.bind(pSwarm, pFounder, false, "", true, true)
	if err := removed.Check(); err != nil || removed.Action.Key != "" || len(removed.Action.Sigs) != 1 {
		t.Fatalf("the removal: %v, %+v", err, removed)
	}
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil || strings.Count(status.String(), pFounder) != 4 ||
		strings.Count(status.String(), "retired") != 2 || strings.Count(status.String(), "; logged") != 3 ||
		strings.Count(status.String(), "; pending") != 1 {
		t.Errorf("the founder's status: %v\n%s", err, status.String())
	}
}

// TestPersonBindPending checks bind on a device no bridge answers on: a binding stays pending, binding it again
// gives the same line and keeps one record of it, and a later bind asks which binding the swarm holds, taken by fingerprint with --previous. With
// a bridge on the machine, bind takes the log's binding, whatever this home signed since.
func TestPersonBindPending(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("founder")
	if err := personInit(io.Discard, false, false, false, false, ""); err != nil {
		t.Fatal(err)
	}
	first := w.bind(pSwarm, pFounder, true, "", false, false)
	again := w.bind(pSwarm, pFounder, true, "", false, false)
	if again.String() != first.String() {
		t.Fatalf("binding a line that was never logged again: %s, not %s", again, first)
	}
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil ||
		strings.Count(status.String(), "; pending: not seen in the log") != 1 {
		t.Errorf("status with no bridge: %v\n%s", err, status.String())
	}

	// A rotation, its root never seen logged: bind can't tell which binding the swarm holds, and says how to name it.
	if err := personInit(io.Discard, false, false, false, true, ""); err != nil {
		t.Fatal(err)
	}
	rec, _ := readPersonRecord(home)
	k1, k2, r := rec.Retired[0], rec.Key, rec.Recovery
	var out bytes.Buffer
	err := personBind(strings.NewReader("yes\n"), &out, pSwarm, pFounder, false, "", false, false, "", nil)
	if err == nil || strings.Count(err.Error(), "--previous ") != 2 ||
		!strings.Contains(err.Error(), "--previous "+fingerprintOf(k1)+","+fingerprintOf(r)+"   if it holds the one") ||
		!strings.Contains(err.Error(), "--previous none   if it holds none") || w.keygen.signs() != 4 {
		t.Fatalf("a bind after a binding never seen logged: %v", err)
	}
	for _, v := range []string{"SHA256:" + strings.Repeat("A", 43), fingerprintOf(k1) + ",SHA256:nope"} {
		if err := personBind(strings.NewReader("yes\n"), &out, pSwarm, pFounder, false, "", false, false, v,
			nil); err == nil || !strings.Contains(err.Error(), "knows no key of that fingerprint") {
			t.Errorf("--previous %s: %v", v, err)
		}
	}
	rotated := w.bindPrevious(pSwarm, pFounder, false, "", false, false,
		strings.TrimPrefix(fingerprintOf(k1), "SHA256:")+","+fingerprintOf(r))
	if err := rotated.Check(); err != nil || rotated.Previous != (person.Binding{Key: k1, Recovery: r}) ||
		rotated.Action.Key != k2 {
		t.Fatalf("the rotation with --previous: %v, %+v", err, rotated)
	}
	rec, _ = readPersonRecord(home)
	if b := rec.Bindings; len(b) != 2 || !b[0].Logged || b[1].Logged || b[1].Line != rotated.String() {
		t.Fatalf("the bindings after --previous: %+v", b)
	}

	// The rotation is never logged, and the founder rotates again with a bridge on the machine: bind replaces the
	// root the log holds, not the rotation this home signed.
	if err := personInit(io.Discard, false, false, false, true, ""); err != nil {
		t.Fatal(err)
	}
	w.attach(first)
	w.reachable = true
	third := w.bind(pSwarm, pFounder, false, "", true, false)
	if err := third.Check(); err != nil || third.Previous != first.Action.Next() {
		t.Fatalf("a bind with the log's binding at hand replaces %+v, not the root %+v", third.Previous,
			first.Action.Next())
	}
	w.attach(third)
	status.Reset()
	if err := personStatus(&status, false); err != nil || strings.Count(status.String(), "; logged") != 2 ||
		strings.Count(status.String(), "; pending") != 1 {
		t.Errorf("status with the bridge: %v\n%s", err, status.String())
	}
	if rec, _ := readPersonRecord(home); !rec.Bindings[2].Logged || rec.Bindings[1].Logged {
		t.Errorf("status didn't record what it saw logged: %+v", rec.Bindings)
	}
}

// TestPersonSignsWithSSHKeygen signs a statement through the real ssh-keygen, where OpenSSH is installed, with the
// statement on its stdin and an ssh-agent socket set that it must not use.
func TestPersonSignsWithSSHKeygen(t *testing.T) {
	p, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen here")
	}
	p, _ = filepath.Abs(p)
	home := t.TempDir()
	s := persontest.Ed25519(persontest.Seed("cmd real ssh-keygen"))
	file := filepath.Join(home, "key")
	if err := os.WriteFile(file, s.OpenSSHPrivateKey(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(home, "agent.sock"))
	st := person.BindingStatement(pSwarm, pFounder, person.Binding{}, person.Action{Key: s.Key.String()})
	sig, err := signStatement(&personRecord{SSHKeygen: p}, home, file, s.Key.String(), st)
	if err != nil {
		t.Fatal(err)
	}
	if want := s.BindingSig(st); sig != want {
		t.Fatalf("ssh-keygen's signature differs from the one Go makes:\n%+v\n%+v", sig, want)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Fatalf("signing left files behind: %v", entries)
	}
	if err := os.WriteFile(noAgentSocket(home), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := signStatement(&personRecord{SSHKeygen: p}, home, file, s.Key.String(), st); err == nil ||
		!strings.Contains(err.Error(), "names the ssh-agent") {
		t.Errorf("signing with something at the no-agent path: %v", err)
	}
}

// TestKeygenEnv checks ssh-keygen gets only what finds the user's home and speaks at the terminal: nothing that runs
// a program to ask the passphrase, loads a library, or picks an agent or a security-key provider init didn't record.
func TestKeygenEnv(t *testing.T) {
	for k, v := range map[string]string{"SSH_ASKPASS": "/tmp/ask", "SSH_ASKPASS_REQUIRE": "force", "DISPLAY": ":0",
		"WAYLAND_DISPLAY": "wayland-0", "SSH_SK_PROVIDER": "/tmp/evil.so", "SSH_SK_HELPER": "/tmp/helper",
		"SSH_AUTH_SOCK": "/tmp/agent.sock", "LD_PRELOAD": "/tmp/x.so", "DYLD_INSERT_LIBRARIES": "/tmp/x.dylib",
		"PATH": "/tmp/bin", "LC_ALL": "C", "LANG": "C.UTF-8", "TERM": "xterm", "HOME": "/home/p", "USER": "p",
		"LOGNAME": "p", "OAS_HOME": "/tmp/oas", "OAS_AGENT_SESSION": "1"} {
		t.Setenv(k, v)
	}
	allowed := []string{"HOME", "USER", "LOGNAME", "LANG", "TERM", "LC_ALL"}
	if runtime.GOOS == "windows" {
		allowed = append(allowed, "USERPROFILE", "USERNAME", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "TEMP", "TMP",
			"HOMEDRIVE", "HOMEPATH", "PROGRAMDATA")
	}
	for _, provider := range []string{"", "/usr/local/lib/libsk.so"} {
		got := map[string]string{}
		for _, e := range keygenEnv("/home/p/.openagentswarm-person/no-ssh-agent", provider) {
			name, v, _ := strings.Cut(e, "=")
			if _, dup := got[name]; dup {
				t.Errorf("%s twice", name)
			}
			got[name] = v
		}
		want := map[string]string{"SSH_AUTH_SOCK": "/home/p/.openagentswarm-person/no-ssh-agent", "HOME": "/home/p",
			"USER": "p", "LOGNAME": "p", "LANG": "C.UTF-8", "TERM": "xterm", "LC_ALL": "C"}
		if provider != "" {
			want["SSH_SK_PROVIDER"] = provider
		}
		for name, v := range got {
			if _, ok := want[name]; !ok && !strings.HasPrefix(name, "LC_") && !slices.ContainsFunc(allowed, func(a string) bool {
				return strings.EqualFold(a, name)
			}) {
				t.Errorf("ssh-keygen gets %s=%s", name, v)
			}
		}
		for name, v := range want {
			if got[name] != v {
				t.Errorf("ssh-keygen gets %s=%q, want %q", name, got[name], v)
			}
		}
	}
}
