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
	"regexp"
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
	says  string // printed at every run, before what ssh-keygen prints of its own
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
	said := c.said
	if said == nil {
		said = io.Discard
	}
	io.WriteString(said, f.says)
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
		fmt.Fprintf(said, "Your identification has been saved in %s\n", path)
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

const (
	fakeKeygenPath = "/opt/fake/bin/ssh-keygen"
	fakeBridgeDir  = "/fake/membership"
)

// fakeTerm is the person's terminal in a test: what oas person shows there, the answers the person types, one per
// question, and text typed ahead of a question, which a flush discards. An answer of typeCode types the code the
// question before it showed.
type fakeTerm struct {
	shown   bytes.Buffer
	answers []string
	ahead   []string
	flushes int
}

func (f *fakeTerm) Write(p []byte) (int, error) { return f.shown.Write(p) }
func (f *fakeTerm) Close() error                { return nil }

func (f *fakeTerm) flush() error {
	f.flushes++
	f.ahead = nil
	return nil
}

func (f *fakeTerm) readLine() (string, error) {
	if len(f.ahead) > 0 {
		s := f.ahead[0]
		f.ahead = f.ahead[1:]
		return s, nil
	}
	if len(f.answers) == 0 {
		return "", io.EOF
	}
	s := f.answers[0]
	f.answers = f.answers[1:]
	if s == typeCode {
		m := codeShown.FindAllStringSubmatch(f.shown.String(), -1)
		if len(m) == 0 {
			return "", errors.New("fake terminal: no code was shown")
		}
		s = m[len(m)-1][1]
	}
	return s, nil
}

// typeCode is the answer that types the code the terminal showed last; codeShown finds it.
const typeCode = "<the code shown>"

var codeShown = regexp.MustCompile(`Type ([A-Z0-9]{5}) to `)

// personWorld is a test's machine: a home folder, OAS_HOME, a person home, the person's terminal, the fake
// ssh-keygen, and the swarm's log as a bridge on the machine would read it, when one answers. A key it moves between
// person homes keeps its signer.
type personWorld struct {
	t         *testing.T
	home      string
	keygen    *fakeKeygen
	term      *fakeTerm
	reachable bool                            // a bridge on this machine answers
	log       map[string]bridge.LoggedBinding // by swarm and principal
	installed map[string]bool                 // programs the test has root install, which checkProgram takes
}

func newPersonWorld(t *testing.T) *personWorld {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Under a umask of 002 the test's folder is group-writable, and every folder above a person home or a program it
	// runs must be writable by no one but its owner.
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OAS_HOME", filepath.Join(home, "oas"))
	t.Setenv("OAS_PERSON_HOME", filepath.Join(home, "person"))
	t.Setenv("OAS_AGENT_SESSION", "")
	t.Setenv("CLAUDECODE", "")
	t.Setenv("OAS_PERSON", "")
	keepTerm, keepKeygen, keepLook, keepBridge, keepCheck, keepMade := openPersonTerm, sshKeygen, lookSSHKeygen,
		bridgeBinding, checkExecutable, homeMade
	t.Cleanup(func() {
		openPersonTerm, sshKeygen, lookSSHKeygen, bridgeBinding, checkExecutable, homeMade = keepTerm, keepKeygen,
			keepLook, keepBridge, keepCheck, keepMade
	})
	w := &personWorld{t: t, home: home, keygen: &fakeKeygen{keys: map[string]persontest.Signer{}},
		term: &fakeTerm{}, log: map[string]bridge.LoggedBinding{}, installed: map[string]bool{fakeKeygenPath: true}}
	openPersonTerm = func() (personTerm, error) { return w.term, nil }
	sshKeygen = w.keygen.run
	lookSSHKeygen = func() (string, error) { return fakeKeygenPath, nil }
	checkExecutable = func(p string) (string, error) {
		if real, err := filepath.EvalSymlinks(p); err == nil && w.installed[real] {
			return real, nil
		}
		if w.installed[p] {
			return p, nil
		}
		return safePath(p)
	}
	bridgeBinding = func(swarm, principal string) (string, bridge.LoggedBinding, bool, error) {
		return fakeBridgeDir, w.log[swarm+" "+principal], w.reachable, nil
	}
	return w
}

// typing gives the person a fresh terminal at which they type answers, one per question.
func (w *personWorld) typing(answers ...string) *fakeTerm {
	w.term = &fakeTerm{answers: answers}
	return w.term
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

// bind runs oas person bind, the person typing the code it shows, and returns the line it printed.
func (w *personWorld) bind(swarm, principal string, root bool, admittedBy string, strike, remove bool,
	signWith ...string) person.Line {
	w.t.Helper()
	return w.bindPrevious(swarm, principal, root, admittedBy, strike, remove, "", signWith...)
}

func (w *personWorld) bindPrevious(swarm, principal string, root bool, admittedBy string, strike, remove bool,
	previous string, signWith ...string) person.Line {
	w.t.Helper()
	var out bytes.Buffer
	term := w.typing(typeCode)
	if err := personBind(&out, swarm, principal, root, admittedBy, strike, remove, previous, signWith); err != nil {
		w.t.Fatalf("bind: %v\n%s%s", err, term.shown.String(), out.String())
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

// TestPersonKeyRefusals checks what oas person refuses before it makes or uses a key: an agent's session, no
// terminal, OAS_PERSON=1 or not, a person home inside OAS_HOME or holding it, by any name, a key in a file beside an
// agent's key, a key without a passphrase.
func TestPersonKeyRefusals(t *testing.T) {
	w := newPersonWorld(t)
	commands := map[string]func() error{
		"init": func() error { return personInit(new(bytes.Buffer), false, false, false, false, "", "") },
		"bind": func() error {
			return personBind(new(bytes.Buffer), pSwarm, pFounder, true, "", false, false, "", nil)
		},
		"admit": func() error { return personAdmit(new(bytes.Buffer), "x") },
	}
	for _, env := range []string{"OAS_AGENT_SESSION", "CLAUDECODE"} {
		t.Setenv(env, "1")
		for name, run := range commands {
			if err := run(); err == nil || !strings.Contains(err.Error(), "an agent's session") {
				t.Errorf("%s with %s=1: %v", name, env, err)
			}
		}
		t.Setenv(env, "")
	}
	// With no terminal to open, OAS_PERSON=1 and a stdin that answers yes don't stand in for one.
	openPersonTerm = func() (personTerm, error) { return nil, errors.New("open /dev/tty: device not configured") }
	t.Setenv("OAS_PERSON", "1")
	for name, run := range commands {
		if err := run(); err == nil || !strings.Contains(err.Error(), "this process has none") ||
			!strings.Contains(err.Error(), "OAS_PERSON=1 doesn't stand in") {
			t.Errorf("%s with no terminal and OAS_PERSON=1: %v", name, err)
		}
	}
	t.Setenv("OAS_PERSON", "")
	openPersonTerm = func() (personTerm, error) { return w.term, nil }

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
			"init": func() error { return personInit(new(bytes.Buffer), true, true, false, false, "", "") },
			"bind": func() error {
				return personBind(new(bytes.Buffer), pSwarm, pFounder, true, "", false,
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
		if err := personInit(new(bytes.Buffer), c.sk, c.recoverySK, c.noRecovery, false, "", ""); err == nil ||
			!strings.Contains(err.Error(), "never sits beside one") {
			t.Errorf("a key in a file beside an agent's key (%+v): %v", c, err)
		}
	}
	for _, p := range []string{"lib/sk.so", filepath.Join(w.home, "no-such-provider.so")} {
		if err := personInit(new(bytes.Buffer), true, true, false, false, p, ""); err == nil ||
			!strings.Contains(err.Error(), "--sk-provider takes the absolute path") {
			t.Errorf("--sk-provider %s: %v", p, err)
		}
	}
	if err := personInit(new(bytes.Buffer), true, true, false, false, "", "bin/ssh-keygen"); err == nil ||
		!strings.Contains(err.Error(), "--ssh-keygen takes an absolute path") {
		t.Errorf("--ssh-keygen bin/ssh-keygen: %v", err)
	}
	if len(w.keygen.calls) != 0 {
		t.Fatalf("ssh-keygen ran before the refusals: %v", w.keygen.calls)
	}
	real := filepath.Join(w.home, "libsk.so.1")
	if err := os.WriteFile(real, []byte("middleware"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.installed[real] = true
	provider := filepath.Join(w.home, "libsk.so")
	if err := os.Symlink(real, provider); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := personInit(&out, true, true, false, false, provider, ""); err != nil {
		t.Fatalf("security keys beside an agent's key, from a person at a terminal: %v", err)
	}
	// The provider that loads is the file checkProgram checked, by SSH_SK_PROVIDER: a -w would name the link, which
	// can be pointed elsewhere after the check, and would override the variable.
	if c := w.keygen.calls[0]; !strings.Contains(strings.Join(c.args, " "), "-t ed25519-sk -O verify-required") ||
		slices.Contains(c.args, "-w") || c.path != fakeKeygenPath || c.provider != real ||
		!slices.Contains(keygenEnv(c.home, c.provider), "SSH_SK_PROVIDER="+real) ||
		!strings.Contains(out.String(), "ssh-keygen: "+fakeKeygenPath) || !strings.Contains(out.String(), provider) {
		t.Fatalf("a security key made with %+v:\n%s", c, out.String())
	}
	if err := personInit(new(bytes.Buffer), true, true, false, false, "", ""); err == nil ||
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
	if err := personInit(new(bytes.Buffer), false, false, true, false, "", ""); err == nil ||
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
	if err := personInit(new(bytes.Buffer), false, false, false, false, "", ""); err != nil {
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
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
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
		if err := personInit(&out, false, false, false, false, "", ""); err == nil || !strings.Contains(err.Error(), c.want) ||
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
	if err := personInit(io.Discard, false, false, false, true, "", ""); err == nil ||
		!strings.Contains(err.Error(), "retired-1 is in the way") {
		t.Errorf("--rotate onto a retired key: %v", err)
	}
	os.Remove(filepath.Join(home, "retired-1"))
	if err := personInit(io.Discard, false, false, false, true, "", ""); err != nil {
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
// bridge on the machine, which the person takes the word of. Each summary and question is on the person's terminal,
// and only the line and what to do with it on stdout.
func TestPersonBindAdmit(t *testing.T) {
	w := newPersonWorld(t)
	w.reachable = true
	founderHome := w.as("founder")
	if err := personInit(new(bytes.Buffer), false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := personBind(new(bytes.Buffer), pSwarm, pFounder, false, "", false, false,
		"", nil); err == nil || !strings.Contains(err.Error(), "either the swarm's root") {
		t.Errorf("a first binding neither root nor admitted: %v", err)
	}
	var out bytes.Buffer
	term := w.typing("no")
	if err := personBind(&out, pShareURL, pFounder, true, "", false, false, "",
		nil); !errors.Is(err, errSaid) || w.keygen.signs() != 0 {
		t.Fatalf("the root, the person typing no: %v\n%s", err, term.shown.String())
	}
	founder, _ := readPersonRecord(founderHome)
	for _, want := range []string{"swarm        " + pSwarm, "principal    " + pFounder, "replaces     none, as the " +
		"log holds it, through the bridge at " + fakeBridgeDir + ": no binding", fingerprintOf(founder.Key) +
		" (a key in a file), bound anew", "recovery     " + fingerprintOf(founder.Recovery), "admitted by  no one",
		"strike       no", "ssh-keygen   " + fakeKeygenPath, "signed by    " + fingerprintOf(founder.Recovery),
		" to sign it: ", "That isn't the code: nothing was signed"} {
		if !strings.Contains(term.shown.String(), want) {
			t.Errorf("bind's summary on the terminal has no %q:\n%s", want, term.shown.String())
		}
	}
	if out.Len() != 0 || term.flushes != 1 || !codeShown.MatchString(term.shown.String()) {
		t.Errorf("bind showed on stdout %q, discarded typed-ahead text %d times, and asked for a code: %v",
			out.String(), term.flushes, codeShown.MatchString(term.shown.String()))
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
	if err := personInit(new(bytes.Buffer), false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	bob, _ := readPersonRecord(filepath.Join(w.home, "bob"))
	asked := w.bind(pSwarm, pBob, false, pFounder, false, false)
	if missing, err := asked.Missing(); err != nil || len(missing) != 1 || missing[0][0] != person.AdmitterSlot {
		t.Fatalf("bob's line before the admission is missing %v (%v)", missing, err)
	}
	out.Reset()
	w.typing(fingerprintOf(bob.Key))
	if err := personAdmit(&out, asked.String()); err == nil ||
		!strings.Contains(err.Error(), "this home's key isn't bound for it") {
		t.Errorf("bob admitting himself: %v", err)
	}

	w.as("founder")
	out.Reset()
	term = w.typing("SHA256:not-it")
	if err := personAdmit(&out, asked.String()); !errors.Is(err, errSaid) ||
		!strings.Contains(term.shown.String(), "nothing was signed") || out.Len() != 0 {
		t.Errorf("an admission with the wrong fingerprint typed: %v\n%s%s", err, term.shown.String(), out.String())
	}
	out.Reset()
	term = w.typing(fingerprintOf(bob.Key), "yes")
	if err := personAdmit(&out, asked.String()); !errors.Is(err, errSaid) || out.Len() != 0 ||
		!strings.Contains(term.shown.String(), "That isn't the code: nothing was signed") {
		t.Errorf("an admission with the right fingerprint and yes for the code: %v\n%s%s", err,
			term.shown.String(), out.String())
	}
	out.Reset()
	term = w.typing(fingerprintOf(bob.Key), typeCode)
	if err := personAdmit(&out, asked.String()); err != nil {
		t.Fatalf("the admission: %v\n%s", err, term.shown.String())
	}
	for _, want := range []string{"principal    " + pBob, "admitted by  " + pFounder, fingerprintOf(bob.Key) +
		" (a key in a file), bound anew", "ssh-keygen   " + fakeKeygenPath, "Type the fingerprint they told you: ",
		" to admit them and sign: "} {
		if !strings.Contains(term.shown.String(), want) {
			t.Errorf("admit's summary on the terminal has no %q:\n%s", want, term.shown.String())
		}
	}
	if strings.Contains(out.String(), "admitted by") || term.flushes != 2 {
		t.Errorf("admit showed its summary on stdout, or discarded typed-ahead text %d times:\n%s", term.flushes,
			out.String())
	}
	admitted := lineIn(t, out.String())
	if err := admitted.Check(); err != nil || admitted.Admitter != founder.Key || len(admitted.Action.Sigs) != 3 {
		t.Fatalf("bob's admitted line: %v, %+v", err, admitted)
	}
	w.attach(admitted)
	out.Reset()
	w.typing(fingerprintOf(bob.Key))
	if err := personAdmit(&out, root.String()); err == nil || !strings.Contains(err.Error(), "no admission") {
		t.Errorf("admitting the root: %v", err)
	}

	// The founder rotates: the new key and the recovery key sign, the old key's votes struck.
	if err := personInit(new(bytes.Buffer), false, false, false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	rotated := w.bind(pSwarm, pFounder, false, "", true, false)
	if err := rotated.Check(); err != nil || rotated.Previous.Key != founder.Key || !rotated.Action.Strike {
		t.Fatalf("the rotation: %v, %+v", err, rotated)
	}
	if shown := w.term.shown.String(); !strings.Contains(shown, "entry sha256:") ||
		!strings.Contains(shown, "hasn't seen it logged") || !strings.Contains(shown, " to take the "+
		"bridge's word that the binding it replaces is logged, and sign it") {
		t.Errorf("the rotation's summary, over a root this home holds as pending:\n%s", shown)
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
	if err := personInit(new(bytes.Buffer), false, false, false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := personBind(new(bytes.Buffer), pSwarm, pFounder, false, "", false, false,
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
// gives the same line and keeps one record of it, and a later bind asks which binding the swarm holds, taken by
// fingerprint with --previous. A bridge on the machine that names another binding than this home last saw logged,
// with bindings pending since, is asked about too, and status shows what it says without recording it.
func TestPersonBindPending(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("founder")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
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
	if err := personInit(io.Discard, false, false, false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	rec, _ := readPersonRecord(home)
	k1, k2, r := rec.Retired[0], rec.Key, rec.Recovery
	var out bytes.Buffer
	err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil)
	if err == nil || strings.Count(err.Error(), "--previous ") != 2 ||
		!strings.Contains(err.Error(), "--previous "+fingerprintOf(k1)+","+fingerprintOf(r)+"   if it holds the one") ||
		!strings.Contains(err.Error(), "--previous none   if it holds none") || w.keygen.signs() != 4 {
		t.Fatalf("a bind after a binding never seen logged: %v", err)
	}
	for _, v := range []string{"SHA256:" + strings.Repeat("A", 43), fingerprintOf(k1) + ",SHA256:nope"} {
		if err := personBind(&out, pSwarm, pFounder, false, "", false, false, v,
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

	// The rotation is never logged, and the founder rotates again with a bridge on the machine that says the log
	// holds the root: with the rotation pending, bind doesn't take its word alone, and the person names the root.
	if err := personInit(io.Discard, false, false, false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	w.attach(first)
	w.reachable = true
	err = personBind(&out, pSwarm, pFounder, false, "", true, false, "", nil)
	if err == nil || !strings.Contains(err.Error(), "the bridge at "+fakeBridgeDir+" says the log holds "+
		previousValue(first.Action.Next())) || !strings.Contains(err.Error(), "--previous "+
		previousValue(first.Action.Next())+"   if it holds the one the bridge names") ||
		!strings.Contains(err.Error(), "--previous "+previousValue(rotated.Action.Next())+"   if it holds the one "+
			"signed") {
		t.Fatalf("a bind with the bridge naming the root and a rotation pending: %v", err)
	}
	third := w.bindPrevious(pSwarm, pFounder, false, "", true, false, previousValue(first.Action.Next()))
	if err := third.Check(); err != nil || third.Previous != first.Action.Next() {
		t.Fatalf("a bind naming the root replaces %+v, not the root %+v", third.Previous, first.Action.Next())
	}
	w.attach(third)
	status.Reset()
	if err := personStatus(&status, false); err != nil || strings.Count(status.String(), "; logged") != 1 ||
		strings.Count(status.String(), "; pending") != 2 || !strings.Contains(status.String(), "pending: the bridge "+
		"at "+fakeBridgeDir+" says the log holds it (entry sha256:") {
		t.Errorf("status with the bridge: %v\n%s", err, status.String())
	}
	if rec, _ := readPersonRecord(home); rec.Bindings[2].Logged || rec.Bindings[1].Logged {
		t.Errorf("status recorded a bridge's word as this home's: %+v", rec.Bindings)
	}
}

// TestPersonSignsWithSSHKeygen signs a statement through the real ssh-keygen, where OpenSSH is installed, with the
// statement on its stdin and an ssh-agent socket set that it must not use, the binary passing the safe-path check.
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
		for _, e := range keygenEnv("/home/p/.openagentswarm-person", provider) {
			name, v, _ := strings.Cut(e, "=")
			if _, dup := got[name]; dup {
				t.Errorf("%s twice", name)
			}
			got[name] = v
		}
		want := map[string]string{"SSH_AUTH_SOCK": noAgent("/home/p/.openagentswarm-person"), "HOME": "/home/p",
			"USER": "p", "LOGNAME": "p", "LANG": "C.UTF-8", "TERM": "xterm", "LC_ALL": "C"}
		if runtime.GOOS != "windows" && want["SSH_AUTH_SOCK"] != "" {
			t.Errorf("ssh-keygen's SSH_AUTH_SOCK is %q, not empty", want["SSH_AUTH_SOCK"])
		}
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
			if g, ok := got[name]; !ok || g != v {
				t.Errorf("ssh-keygen gets %s=%q (set %v), want %q", name, g, ok, v)
			}
		}
	}
}

// TestPersonTypedAheadAnswersNothing checks text typed before a question, or pasted ahead of it, is discarded before
// the answer is read: a yes typed while bind shows the change, and a fingerprint typed ahead at admit, sign nothing
// when the person then answers otherwise. Nor does an answer other than the code the terminal showed: yes, a code
// from an earlier question, or none.
func TestPersonTypedAheadAnswersNothing(t *testing.T) {
	w := newPersonWorld(t)
	w.reachable = true
	w.as("founder")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	w.term = &fakeTerm{ahead: []string{"yes"}, answers: []string{"no"}}
	var out bytes.Buffer
	if err := personBind(&out, pSwarm, pFounder, true, "", false, false, "", nil); !errors.Is(err, errSaid) ||
		w.keygen.signs() != 0 {
		t.Fatalf("bind with yes typed ahead and no typed after the question: %v, %d signatures", err,
			w.keygen.signs())
	}
	earlier := codeShown.FindStringSubmatch(w.term.shown.String())[1]
	for _, typed := range []string{"yes", "y", "", earlier, "AAAAA"} {
		w.typing(typed)
		if err := personBind(&out, pSwarm, pFounder, true, "", false, false, "", nil); !errors.Is(err, errSaid) ||
			w.keygen.signs() != 0 {
			t.Fatalf("bind with %q typed for the code: %v, %d signatures", typed, err, w.keygen.signs())
		}
	}
	codes := map[string]bool{earlier: true}
	for range 20 {
		w.typing("no")
		personBind(io.Discard, pSwarm, pFounder, true, "", false, false, "", nil)
		code := codeShown.FindStringSubmatch(w.term.shown.String())[1]
		if strings.ContainsAny(code, "0O1IL2Z5S8B") {
			t.Fatalf("a code with a character one may read as another: %s", code)
		}
		codes[code] = true
	}
	if len(codes) < 19 {
		t.Fatalf("21 questions showed %d codes", len(codes))
	}
	root := w.bind(pSwarm, pFounder, true, "", false, false)
	w.attach(root)

	w.as("bob")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	bob, _ := readPersonRecord(filepath.Join(w.home, "bob"))
	asked := w.bind(pSwarm, pBob, false, pFounder, false, false)
	w.as("founder")
	signs := w.keygen.signs()
	w.term = &fakeTerm{ahead: []string{fingerprintOf(bob.Key)}, answers: []string{""}}
	if err := personAdmit(&out, asked.String()); !errors.Is(err, errSaid) || w.keygen.signs() != signs {
		t.Fatalf("admit with the fingerprint typed ahead: %v, %d signatures", err, w.keygen.signs()-signs)
	}
}

// TestPersonShowsNoEscapes checks nothing a line or a bridge carries reaches the terminal raw: a line whose
// principal holds escape sequences doesn't read, a bridge's binding whose key isn't a key is refused before anything
// is shown or signed, and a fingerprint is never a key's raw text.
func TestPersonShowsNoEscapes(t *testing.T) {
	w := newPersonWorld(t)
	w.reachable = true
	home := w.as("founder")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	w.attach(w.bind(pSwarm, pFounder, true, "", false, false))
	raw := func(s string) bool { return strings.ContainsAny(s, "\x1b\x07\x9b") }
	signs := w.keygen.signs()

	n := persontest.Ed25519(persontest.Seed("escapes newcomer"))
	evil := pBob + "\x1b[2K\r\x1b[1A\x1b[2K  principal    anon:somebodyelse\x1b]52;c;eWVz\x07"
	l := person.Line{Swarm: pSwarm, Principal: evil, Action: person.Action{Key: n.Key.String(), AdmittedBy: pFounder}}
	l.Action.Sigs = append(l.Action.Sigs, n.BindingSig(l.Statement()))
	var out bytes.Buffer
	term := w.typing(n.Key.Fingerprint())
	err := personAdmit(&out, l.String())
	if err == nil || raw(err.Error()) || raw(out.String()) || raw(term.shown.String()) || w.keygen.signs() != signs {
		t.Fatalf("admitting a line whose principal holds escapes: %v, %d signatures\n%q\n%q", err, w.keygen.signs(),
			term.shown.String(), out.String())
	}

	rec, _ := readPersonRecord(home)
	w.log[pSwarm+" "+pFounder] = bridge.LoggedBinding{Key: "\x1b[1A\x1b[2K\x1b[8m not a key", Recovery: rec.Recovery,
		Entry: "sha256:" + strings.Repeat("e", 64)}
	term = w.typing(typeCode)
	err = personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil)
	if err == nil || !strings.Contains(err.Error(), "whose key isn't a person key") || raw(err.Error()) ||
		raw(out.String()) || term.shown.Len() != 0 || w.keygen.signs() != signs {
		t.Fatalf("a bridge's binding whose key isn't a key: %v\n%q\n%q", err, term.shown.String(), out.String())
	}
	w.log[pSwarm+" "+pFounder] = bridge.LoggedBinding{Key: rec.Key, Recovery: rec.Recovery, Entry: "\x1b[2Jentry"}
	if err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "no entry's id") || raw(err.Error()) {
		t.Fatalf("a bridge's binding whose entry isn't an entry's id: %v", err)
	}
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil || raw(status.String()) {
		t.Fatalf("status with a bridge answering escapes: %v\n%q", err, status.String())
	}
	if got := fingerprintOf("\x1b]52;c;eWVz\x07"); got != "(not a key)" {
		t.Errorf("the fingerprint of a text that isn't a key: %q", got)
	}
	if got := person.Describe([]string{"\x1b[2J", person.AdmitterSlot}); raw(got) {
		t.Errorf("a slot described: %q", got)
	}
	err = runPerson([]string{"bind", "--swarm", pSwarm, "--principal", pFounder, "--previous", "\x1b[31mSHA256:x"})
	if err == nil || raw(err.Error()) {
		t.Errorf("an error naming what was given: %q", err)
	}
}

// TestPersonBridgeIsOnlyItsWord checks a bridge on the machine decides nothing in this home's records: status shows
// what it says without recording it, bind names it as the source of the binding it replaces and asks before taking
// its word for a binding this home holds as pending, and a bridge naming a binding this home has no record of is
// asked about with --previous.
func TestPersonBridgeIsOnlyItsWord(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("founder")
	if err := personInit(io.Discard, false, false, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	root := w.bind(pSwarm, pFounder, true, "", false, false)
	signs := w.keygen.signs()
	w.reachable = true
	w.attach(root) // the bridge says so, whether or not the log holds it
	var status bytes.Buffer
	if err := personStatus(&status, false); err != nil || !strings.Contains(status.String(), "pending: the bridge at "+
		fakeBridgeDir+" says the log holds it") {
		t.Fatalf("status: %v\n%s", err, status.String())
	}
	if rec, _ := readPersonRecord(home); rec.Bindings[0].Logged {
		t.Fatal("status recorded the bridge's word as this home's")
	}
	if err := personInit(io.Discard, false, false, false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	term := w.typing("no")
	var out bytes.Buffer
	if err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil); !errors.Is(err, errSaid) ||
		w.keygen.signs() != signs {
		t.Fatalf("a rotation over the root the bridge vouches for, the person typing no: %v", err)
	}
	if shown := term.shown.String(); !strings.Contains(shown, "replaces     "+previousValue(root.Action.Next())+
		", as the log holds it, through the bridge at "+fakeBridgeDir+", entry sha256:") ||
		!strings.Contains(shown, "this home signed it") || !strings.Contains(shown, "take the bridge's word") {
		t.Fatalf("the summary names no source:\n%s", shown)
	}
	if rec, _ := readPersonRecord(home); rec.Bindings[0].Logged {
		t.Fatal("the person said no, and the root was recorded logged")
	}
	w.reachable = false
	if err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil); err == nil ||
		!strings.Contains(err.Error(), "--previous") {
		t.Fatalf("with no bridge, after the person declined its word: %v", err)
	}

	// A bridge that names a binding this home never signed nor saw: bind asks, and signs nothing.
	w.reachable = true
	stranger := persontest.Ed25519(persontest.Seed("a key the bridge names"))
	w.log[pSwarm+" "+pFounder] = bridge.LoggedBinding{Key: stranger.Key.String(), Entry: "sha256:" +
		strings.Repeat("f", 64)}
	term = w.typing(typeCode)
	err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil)
	if err == nil || !strings.Contains(err.Error(), "doesn't take the bridge's word alone") ||
		!strings.Contains(err.Error(), "--previous "+stranger.Key.Fingerprint()+"   if it holds the one the bridge "+
			"names") || term.shown.Len() != 0 || w.keygen.signs() != signs {
		t.Fatalf("a bridge naming a binding this home has no record of: %v", err)
	}
	w.log[pSwarm+" "+pBob] = w.log[pSwarm+" "+pFounder]
	term = w.typing(typeCode)
	err = personBind(&out, pSwarm, pBob, false, "", false, false, "", nil)
	if err == nil || !strings.Contains(err.Error(), "doesn't take the bridge's word alone") ||
		!strings.Contains(err.Error(), "--previous none   if it holds none of those") || term.shown.Len() != 0 ||
		w.keygen.signs() != signs {
		t.Fatalf("a bridge naming a binding of a principal this home never bound: %v", err)
	}
}
