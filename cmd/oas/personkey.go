package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
)

// oas person: the person key, made and used on the person's own device (docs/protocol.md, "Person keys"). It lives in
// a home of its own, never under OAS_HOME, that only its user can write, and signs through the ssh-keygen init
// recorded, on its own key file and never through ssh-agent, with the statement on stdin and any passphrase or PIN
// asked at the terminal. Before it signs, it shows the change in plain words and has the person type yes. Making or
// using it is refused in an agent's session, and a software key is refused beside an agent's key. These stop
// mistakes, not an agent that controls the machine or the person's account: a device that runs no agent, and the
// person logged in to their own account there rather than switched to it from an agent's shell, is what does.

// personHomeEnv names the person home in place of ~/.openagentswarm-person.
const personHomeEnv = "OAS_PERSON_HOME"

// personHome is where the person key lives, as an absolute path.
func personHome() string {
	h := os.Getenv("OAS_PERSON_HOME")
	if h == "" {
		d, _ := os.UserHomeDir()
		h = filepath.Join(d, ".openagentswarm-person")
	}
	if a, err := filepath.Abs(h); err == nil {
		return a
	}
	return h
}

// oasHomes are the folders memberships live in on this machine: OAS_HOME's, and the default one.
func oasHomes() []string {
	d, _ := os.UserHomeDir()
	return slices.Compact([]string{bridge.Home(), filepath.Join(d, ".openagentswarm")})
}

// agentKeysHere are the agent keys of memberships on this machine.
func agentKeysHere() []string {
	var out []string
	for _, h := range oasHomes() {
		keys, _ := filepath.Glob(filepath.Join(h, "swarms", "*", "*", "agent.key"))
		out = append(out, keys...)
	}
	return out
}

// resolvedPath is path made absolute with the links in the longest part of it that exists resolved, so two names of
// one folder compare equal.
func resolvedPath(path string) string {
	a, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := ""
	for p := a; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return a
		}
		rest, p = filepath.Join(filepath.Base(p), rest), parent
	}
}

// namesFold is whether this system's file names usually ignore case, as macOS's and Windows' do.
var namesFold = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// insideDir reports whether path is dir or inside it, links resolved, and case ignored where file names ignore it.
func insideDir(path, dir string) bool {
	a, b := resolvedPath(path), resolvedPath(dir)
	if namesFold {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	rel, err := filepath.Rel(b, a)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// checkPersonPlace refuses a person home inside a folder memberships live in, or holding one.
func checkPersonPlace(home string) error {
	for _, h := range oasHomes() {
		if insideDir(home, h) {
			return fmt.Errorf("the person home %s is inside %s, where memberships live: name another with %s",
				home, h, personHomeEnv)
		}
		if insideDir(h, home) {
			return fmt.Errorf("the person home %s holds %s, where memberships live: name another with %s",
				home, h, personHomeEnv)
		}
	}
	return nil
}

// checkPersonHome is what every command that reads the person home checks first: where it is, and on Unix that it
// is its user's alone.
func checkPersonHome(home string) error {
	if err := checkPersonPlace(home); err != nil {
		return err
	}
	return homeOwned(home)
}

// personRecord is person.json: the public halves of the home's keys, the ssh-keygen and security-key provider init
// recorded, and the bindings it signed.
type personRecord struct {
	Key        string          `json:"key"`
	Recovery   string          `json:"recovery,omitempty"`
	Retired    []string        `json:"retired,omitempty"` // keys init --rotate replaced, oldest first
	SSHKeygen  string          `json:"ssh_keygen"`
	SKProvider string          `json:"sk_provider,omitempty"`
	Bindings   []personBinding `json:"bindings,omitempty"`
}

// personBinding is a binding this home signed: the binding it replaces and the one it makes, the line it printed,
// and whether this home has seen it in the swarm's log. Until it has, it is pending.
type personBinding struct {
	Swarm      string         `json:"swarm"`
	Principal  string         `json:"principal"`
	Previous   person.Binding `json:"previous"`
	Key        string         `json:"key,omitempty"`
	Recovery   string         `json:"recovery,omitempty"`
	AdmittedBy string         `json:"admitted_by,omitempty"`
	Strike     bool           `json:"strike,omitempty"`
	Line       string         `json:"line,omitempty"`
	Logged     bool           `json:"logged,omitempty"`
	Made       time.Time      `json:"made"`
}

func (b personBinding) binding() person.Binding {
	return person.Binding{Key: b.Key, Recovery: b.Recovery}
}

// change is the binding b signs, without its line or what this home knows of it.
func (b personBinding) change() personBinding {
	b.Line, b.Logged, b.Made = "", false, time.Time{}
	return b
}

// record keeps b among the bindings this home signed, in place of a pending one it signs again.
func (r *personRecord) record(b personBinding) {
	if i := slices.IndexFunc(r.Bindings, func(x personBinding) bool {
		return !x.Logged && x.change() == b.change()
	}); i >= 0 {
		r.Bindings[i] = b
		return
	}
	r.Bindings = append(r.Bindings, b)
}

func readPersonRecord(home string) (*personRecord, error) {
	raw, err := os.ReadFile(filepath.Join(home, "person.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no person key in %s: make one with oas person init", home)
	}
	if err != nil {
		return nil, err
	}
	var r personRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(home, "person.json"), err)
	}
	return &r, nil
}

func (r *personRecord) save(home string) error {
	raw, _ := json.MarshalIndent(r, "", "  ")
	tmp := filepath.Join(home, "person.json.tmp")
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(home, "person.json"))
}

// checkFiles refuses a home whose .pub files hold other keys than person.json names: something changed one.
func (r *personRecord) checkFiles(home string) error {
	names := map[string]string{"key": r.Key, "recovery": r.Recovery}
	for i, k := range r.Retired {
		names[fmt.Sprintf("retired-%d", i+1)] = k
	}
	for name, want := range names {
		pub := filepath.Join(home, name+".pub")
		got, err := readPublicKey(pub)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s holds %s, and person.json names %s for it: something changed the person home, so "+
				"nothing is signed until you know what", pub, fingerprintOf(got), orNone(fingerprintOf(want)))
		}
	}
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// since is the binding of principal in swarm this home last saw logged, the empty one if none, and the bindings it
// signed for them after it that it hasn't seen logged.
func (r *personRecord) since(swarm, principal string) (person.Binding, []personBinding) {
	var base person.Binding
	var pending []personBinding
	for _, b := range r.Bindings {
		if b.Swarm != swarm || b.Principal != principal {
			continue
		}
		if b.Logged {
			base, pending = b.binding(), nil
		} else {
			pending = append(pending, b)
		}
	}
	return base, pending
}

// markLogged marks the last binding this home signed for principal in swarm that makes b as seen in the log.
func (r *personRecord) markLogged(swarm, principal string, b person.Binding) {
	for i := len(r.Bindings) - 1; i >= 0; i-- {
		if x := &r.Bindings[i]; x.Swarm == swarm && x.Principal == principal && x.binding() == b && !b.Empty() {
			x.Logged = true
			return
		}
	}
}

// current is the binding of principal in swarm: the log's, through a bridge on this machine if one answers, else the
// last this home signed.
func (r *personRecord) current(swarm, principal string) person.Binding {
	if lb, ok := loggedBinding(swarm, principal); ok {
		return person.Binding{Key: lb.Key, Recovery: lb.Recovery}
	}
	for i := len(r.Bindings) - 1; i >= 0; i-- {
		if b := r.Bindings[i]; b.Swarm == swarm && b.Principal == principal {
			return b.binding()
		}
	}
	return person.Binding{}
}

// knownKeys are the texts of the keys this home has held or bound, and those in files, by fingerprint.
func (r *personRecord) knownKeys(files map[string]string) map[string]string {
	out := map[string]string{}
	add := func(k string) {
		if k != "" {
			out[fingerprintOf(k)] = k
		}
	}
	for _, k := range append([]string{r.Key, r.Recovery}, r.Retired...) {
		add(k)
	}
	for _, b := range r.Bindings {
		for _, k := range []string{b.Key, b.Recovery, b.Previous.Key, b.Previous.Recovery} {
			add(k)
		}
	}
	for k := range files {
		add(k)
	}
	return out
}

// previousFlag reads --previous: none, or the bound key's fingerprint (none for no key) and the recovery key's after
// a comma, each a key this home knows.
func (r *personRecord) previousFlag(v string, files map[string]string) (person.Binding, error) {
	if v == "none" {
		return person.Binding{}, nil
	}
	known := r.knownKeys(files)
	text := func(fp string) (string, error) {
		fp = strings.TrimSpace(fp)
		if fp == "none" {
			return "", nil
		}
		if !strings.HasPrefix(fp, "SHA256:") {
			fp = "SHA256:" + fp
		}
		if k, ok := known[fp]; ok {
			return k, nil
		}
		return "", fmt.Errorf("--previous names %s, and this home knows no key of that fingerprint: give its file "+
			"with --sign-with (its .pub beside it)", fp)
	}
	keyFP, recFP, _ := strings.Cut(v, ",")
	var b person.Binding
	var err error
	if b.Key, err = text(keyFP); err != nil {
		return b, err
	}
	if recFP != "" {
		if b.Recovery, err = text(recFP); err != nil {
			return b, err
		}
	}
	return b, nil
}

// previous is the binding a new binding next of principal in swarm replaces: the one --previous names; else the one
// the log holds, read through a bridge on this machine; else the last this home saw logged, when no binding it signed
// since is pending or each pending one makes next again, its line never logged. Otherwise it can't tell which binding
// the swarm holds, and says how to name it.
func (r *personRecord) previous(swarm, principal, flagValue string, next person.Binding,
	files map[string]string) (person.Binding, error) {
	if flagValue != "" {
		b, err := r.previousFlag(flagValue, files)
		if err == nil {
			r.markLogged(swarm, principal, b)
		}
		return b, err
	}
	if lb, ok := loggedBinding(swarm, principal); ok {
		b := person.Binding{Key: lb.Key, Recovery: lb.Recovery}
		r.markLogged(swarm, principal, b)
		return b, nil
	}
	base, pending := r.since(swarm, principal)
	var other []personBinding
	for _, p := range pending {
		if p.binding() != next && !slices.ContainsFunc(other, func(o personBinding) bool {
			return o.binding() == p.binding()
		}) {
			other = append(other, p)
		}
	}
	if len(other) == 0 {
		return base, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "this home signed bindings for %s in %s that it hasn't seen in the log, so it can't tell which "+
		"the swarm holds. Say which with --previous:", principal, swarm)
	for _, p := range other {
		fmt.Fprintf(&b, "\n  --previous %s   if it holds the one signed %s", previousValue(p.binding()),
			p.Made.Format("2006-01-02 15:04"))
	}
	fmt.Fprintf(&b, "\n  --previous %s   if it holds none of those", previousValue(base))
	fmt.Fprintf(&b, "\noas person status on a machine of an agent of %s shows the binding its log holds.", principal)
	return person.Binding{}, errors.New(b.String())
}

// previousValue is --previous's value for b.
func previousValue(b person.Binding) string {
	switch {
	case b.Empty():
		return "none"
	case b.Recovery == "":
		return fingerprintOf(b.Key)
	}
	return orNone(fingerprintOf(b.Key)) + "," + fingerprintOf(b.Recovery)
}

// loggedBinding is principal's binding in swarm as the log holds it, read through the bridge of a membership on this
// machine in that swarm, and whether one answered. Tests swap it.
var loggedBinding = func(swarm, principal string) (bridge.LoggedBinding, bool) {
	for _, dir := range membershipsIn(swarm) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var got map[string]bridge.LoggedBinding
		err := bridge.NewPassiveClient(dir).Call(ctx, "/person-keys?principal="+url.QueryEscape(principal), nil, &got)
		cancel()
		if err == nil {
			return got[principal], true
		}
	}
	return bridge.LoggedBinding{}, false
}

// membershipsIn are the membership folders on this machine in swarm, or in any swarm for "".
func membershipsIn(swarm string) []string {
	var out []string
	for _, h := range oasHomes() {
		cfgs, _ := filepath.Glob(filepath.Join(h, "swarms", "*", "*", "config.json"))
		for _, c := range cfgs {
			dir := filepath.Dir(c)
			if cfg, err := bridge.ReadConfig(dir); err == nil && (swarm == "" || cfg.SwarmID == swarm) &&
				!slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

// keygenCall is a run of ssh-keygen: the binary init recorded, the security-key provider it recorded, the person
// home, its arguments, and what it signs, read on stdin; with no stdin it has the person's terminal.
type keygenCall struct {
	path, provider, home string
	args                 []string
	stdin                []byte
	quiet                bool
}

// sshKeygen runs ssh-keygen with keygenEnv's environment and returns what it printed on stdout when it signs; quiet
// discards what it prints. Tests swap it.
var sshKeygen = func(c keygenCall) ([]byte, error) {
	sock := noAgentSocket(c.home)
	if _, err := os.Lstat(sock); err == nil {
		return nil, fmt.Errorf("%s exists, and it names the ssh-agent ssh-keygen must not ask: remove it", sock)
	}
	cmd := exec.Command(c.path, c.args...)
	cmd.Env = keygenEnv(sock, c.provider)
	var stdout bytes.Buffer
	switch {
	case c.quiet:
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	case c.stdin != nil:
		cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(c.stdin), &stdout, os.Stderr
	default:
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s, the ssh-keygen this person home recorded, isn't there: put the path of "+
				"OpenSSH's ssh-keygen in person.json's ssh_keygen", c.path)
		}
		return nil, fmt.Errorf("ssh-keygen %s: %w", c.args[0], err)
	}
	return stdout.Bytes(), nil
}

// noAgentSocket is the SSH_AUTH_SOCK ssh-keygen gets: a path in the person home that nothing is at, so it asks no
// ssh-agent, where an empty one leaves Windows' OpenSSH to its default agent.
func noAgentSocket(home string) string { return filepath.Join(home, "no-ssh-agent") }

// keygenEnv is all ssh-keygen gets of the environment: what finds the user's home and speaks at the terminal, the
// SSH_AUTH_SOCK of no agent, and the security-key provider init recorded. Nothing names a program to ask the
// passphrase or PIN of (SSH_ASKPASS, DISPLAY), or another provider, so ssh-keygen asks at the terminal and signs only
// with what init chose.
func keygenEnv(sock, provider string) []string {
	keep := []string{"HOME", "USER", "LOGNAME", "LANG", "TERM"}
	if runtime.GOOS == "windows" {
		keep = append(keep, "USERPROFILE", "USERNAME", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "TEMP", "TMP",
			"HOMEDRIVE", "HOMEPATH", "PROGRAMDATA")
	}
	var env []string
	for _, e := range os.Environ() {
		name, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(name, "LC_") || slices.ContainsFunc(keep, func(k string) bool {
			return k == name || (runtime.GOOS == "windows" && strings.EqualFold(k, name))
		}) {
			env = append(env, e)
		}
	}
	env = append(env, "SSH_AUTH_SOCK="+sock)
	if provider != "" {
		env = append(env, "SSH_SK_PROVIDER="+provider)
	}
	return env
}

// lookSSHKeygen finds ssh-keygen on PATH, as an absolute path, for init to record. Tests swap it.
var lookSSHKeygen = func() (string, error) {
	p, err := exec.LookPath("ssh-keygen")
	if err != nil {
		return "", errors.New("ssh-keygen isn't installed: install OpenSSH (its client tools), then run this again")
	}
	return filepath.Abs(p)
}

// refuseInAgentSession refuses what only the person does, in an agent's session or with no person at the terminal.
func refuseInAgentSession(what string) error {
	if agentSession() {
		return fmt.Errorf("%s is the person's own act, and this runs in an agent's session (OAS_AGENT_SESSION or "+
			"CLAUDECODE is set): run it in your own terminal, on a device that runs no agent", what)
	}
	if !personAtTerminal() {
		return notThePerson(what)
	}
	return nil
}

func runPerson(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: oas person init|bind|admit|attach|status")
	}
	sub, args := args[0], args[1:]
	parse := func(fs *flag.FlagSet) []string {
		var pos []string
		for rest := args; len(rest) > 0; {
			if errors.Is(fs.Parse(rest), flag.ErrHelp) {
				return nil
			}
			if rest = fs.Args(); len(rest) > 0 {
				pos, rest = append(pos, rest[0]), rest[1:]
			}
		}
		return pos
	}
	switch sub {
	case "init":
		fs := newFlagSet("person init", flag.ExitOnError)
		sk := fs.Bool("sk", false, "make the key on a FIDO security key, each signature a touch and a PIN")
		recoverySK := fs.Bool("recovery-sk", false, "make the recovery key on a security key too: a second one")
		noRecovery := fs.Bool("no-recovery", false, "make no recovery key: a stolen key can then be replaced only "+
			"by the swarm's people")
		rotate := fs.Bool("rotate", false, "make a new key in place of this home's, keeping the old one to sign "+
			"the change (oas person bind)")
		provider := fs.String("sk-provider", "", "the security-key middleware ssh-keygen uses, as an absolute "+
			"path, where its own build has none (macOS's): recorded, and shown at every signature")
		parse(fs)
		return personInit(os.Stdout, *sk, *recoverySK, *noRecovery, *rotate, *provider)
	case "bind":
		fs := newFlagSet("person bind", flag.ExitOnError)
		swarm := fs.String("swarm", "", "the swarm: its id, or its share link")
		principal := fs.String("principal", "", "your principal in it, as oas status on your agent's machine shows")
		root := fs.Bool("root", false, "the swarm's first binding, the founder's, which no one admits")
		admittedBy := fs.String("admitted-by", "", "the principal whose person admits you, for a first binding")
		strike := fs.Bool("strike", false, "drop the votes the replaced key signed on open proposals")
		remove := fs.Bool("remove", false, "bind no key, keeping the recovery key: for a key that may be stolen")
		previous := fs.String("previous", "", "the binding the swarm holds, which this one replaces: the key's "+
			"fingerprint (none for no key), then a comma and the recovery key's if one is bound; or none")
		var signWith multi
		fs.Var(&signWith, "sign-with", "a private key file to sign with besides this home's, such as the recovery "+
			"key once moved away (repeatable; its .pub beside it)")
		parse(fs)
		return personBind(os.Stdin, os.Stdout, *swarm, *principal, *root, *admittedBy, *strike, *remove, *previous,
			signWith)
	case "admit":
		fs := newFlagSet("person admit", flag.ExitOnError)
		pos := parse(fs)
		if len(pos) != 1 {
			return errors.New("usage: oas person admit <line>, the line oas person bind printed for the new person")
		}
		return personAdmit(os.Stdin, os.Stdout, pos[0])
	case "attach":
		fs := newFlagSet("person attach", flag.ExitOnError)
		sw := fs.String("swarm", "", "swarm name")
		ag := fs.String("agent", "", "agent id")
		dirFlag := fs.String("dir", "", "membership folder")
		pos := parse(fs)
		if len(pos) != 1 {
			return errors.New("usage: oas person attach <line>, on a machine of an agent of the line's principal")
		}
		dir := *dirFlag
		if dir == "" {
			var err error
			if dir, err = pickMembership(*sw, *ag); err != nil {
				return err
			}
		}
		return personAttach(os.Stdout, dir, pos[0])
	case "status":
		fs := newFlagSet("person status", flag.ExitOnError)
		jsonOut := fs.Bool("json", false, "print JSON even at a terminal")
		parse(fs)
		return personStatus(os.Stdout, *jsonOut || !isTerminal(os.Stdout))
	}
	return fmt.Errorf("unknown person command %q (oas person init|bind|admit|attach|status)", sub)
}

// keyFiles are the names of the files a person home keeps keys in: the key, the recovery key, a key init is making,
// and the keys --rotate retired.
func keyFiles(home string) []string {
	var out []string
	for _, n := range []string{"key", "recovery", "key.new", "recovery.new"} {
		for _, ext := range []string{"", ".pub"} {
			if _, err := os.Lstat(filepath.Join(home, n+ext)); err == nil {
				out = append(out, n+ext)
			}
		}
	}
	retired, _ := filepath.Glob(filepath.Join(home, "retired-*"))
	for _, r := range retired {
		out = append(out, filepath.Base(r))
	}
	return out
}

// freshHome refuses to make keys in a home that holds any, or a person.json: init writes over no key, whatever
// person.json says or fails to.
func freshHome(home string) error {
	if _, err := os.Lstat(filepath.Join(home, "person.json")); err == nil {
		rec, err := readPersonRecord(home)
		if err != nil {
			return fmt.Errorf("%v, and init writes over no key: mend person.json (oas person status reads it when it "+
				"is right), or move %s aside and run oas person init again, keeping the folder you moved: a key a "+
				"swarm binds still signs for you", err, home)
		}
		return fmt.Errorf("%s already holds a person key, %s: oas person status shows it, and --rotate makes a "+
			"new one in its place", home, fingerprintOf(rec.Key))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if files := keyFiles(home); len(files) > 0 {
		return fmt.Errorf("%s holds %s but no person.json, and init writes over no key: put back person.json if you "+
			"have it, or move %s aside and run oas person init again, keeping the folder you moved: a key a swarm "+
			"binds still signs for you", home, strings.Join(files, ", "), home)
	}
	return nil
}

// personInit makes the home's key, and its recovery key unless told not to.
func personInit(out io.Writer, sk, recoverySK, noRecovery, rotate bool, provider string) error {
	if err := refuseInAgentSession("making a person key"); err != nil {
		return err
	}
	home := personHome()
	if err := checkPersonPlace(home); err != nil {
		return err
	}
	if keys := agentKeysHere(); len(keys) > 0 && (!sk || (!noRecovery && !rotate && !recoverySK)) {
		return fmt.Errorf("an agent's key is on this machine (%s), and a software person key never sits beside one: "+
			"make the key on a device that runs no agent, or on security keys (--sk --recovery-sk, or --sk "+
			"--no-recovery) from a user account no agent runs as", keys[0])
	}
	if provider != "" {
		if fi, err := os.Stat(provider); !filepath.IsAbs(provider) || err != nil || !fi.Mode().IsRegular() {
			return fmt.Errorf("--sk-provider takes the absolute path of the security-key middleware, a file; %s "+
				"isn't one", provider)
		}
	}
	if err := fixHomePerms(home); err != nil {
		return err
	}
	if err := homeOwned(home); err != nil {
		return err
	}
	var rec *personRecord
	var err error
	retired := ""
	if rotate {
		if rec, err = readPersonRecord(home); err != nil {
			return err
		}
		if err := rec.checkFiles(home); err != nil {
			return err
		}
		retired = fmt.Sprintf("retired-%d", len(rec.Retired)+1)
		for _, f := range []string{"key", retired, retired + ".pub"} {
			_, err := os.Lstat(filepath.Join(home, f))
			if exists := err == nil; exists == (f == "key") {
				continue
			}
			return fmt.Errorf("--rotate moves %s to %s, and %s: move what is in the way aside", filepath.Join(home, "key"),
				filepath.Join(home, retired), map[bool]string{true: "there is no key to move",
					false: filepath.Join(home, f) + " is in the way"}[f == "key"])
		}
	} else {
		if err := freshHome(home); err != nil {
			return err
		}
		rec = &personRecord{}
	}
	if rec.SSHKeygen == "" {
		if rec.SSHKeygen, err = lookSSHKeygen(); err != nil {
			return err
		}
	}
	if provider != "" {
		rec.SKProvider = provider
	}
	fmt.Fprintf(out, "ssh-keygen: %s\n", rec.SSHKeygen)
	if rec.SKProvider != "" {
		fmt.Fprintf(out, "Security-key provider: %s\n", rec.SKProvider)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	key, err := makePersonKey(out, rec, home, "key.new", sk)
	if err != nil {
		return err
	}
	recovery := ""
	if !noRecovery && !rotate {
		fmt.Fprintln(out, "Now the recovery key, which replaces the key if it is lost or stolen.")
		if recovery, err = makePersonKey(out, rec, home, "recovery.new", recoverySK); err != nil {
			removeKeyFile(home, "key.new")
			return err
		}
	}
	moves := [][2]string{{"key.new", "key"}}
	if rotate {
		moves = [][2]string{{"key", retired}, {"key.new", "key"}}
		rec.Retired = append(rec.Retired, rec.Key)
	}
	if recovery != "" {
		moves, rec.Recovery = append(moves, [2]string{"recovery.new", "recovery"}), recovery
	}
	for _, m := range moves {
		for _, ext := range []string{"", ".pub"} {
			if err := os.Rename(filepath.Join(home, m[0]+ext), filepath.Join(home, m[1]+ext)); err != nil {
				return err
			}
		}
	}
	rec.Key = key
	if err := rec.save(home); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nYour person key: %s, in %s.\n", fingerprintOf(rec.Key), home)
	if rotate {
		fmt.Fprintln(out, "It replaces "+fingerprintOf(rec.Retired[len(rec.Retired)-1])+" once you bind it: oas "+
			"person bind --swarm <swarm> --principal <principal>, for each swarm.")
	}
	if recovery != "" {
		fmt.Fprintf(out, "Your recovery key: %s. Once your first binding is signed, move %s and its .pub to "+
			"storage you keep apart, such as a USB stick: oas person bind asks for it with --sign-with.\n",
			fingerprintOf(rec.Recovery), filepath.Join(home, "recovery"))
	}
	return nil
}

func removeKeyFile(home, name string) {
	os.Remove(filepath.Join(home, name))
	os.Remove(filepath.Join(home, name+".pub"))
}

// makePersonKey has ssh-keygen make a key named name in home, where nothing of that name is, and returns its text. A
// software key must have a passphrase, its file encrypted with 100 rounds of bcrypt; a security key's handle asks for a
// touch and the PIN at every signature.
func makePersonKey(out io.Writer, rec *personRecord, home, name string, sk bool) (string, error) {
	path := filepath.Join(home, name)
	for _, ext := range []string{"", ".pub"} {
		if _, err := os.Lstat(path + ext); err == nil {
			return "", fmt.Errorf("%s is in the way, and init writes over no key: move it aside", path+ext)
		}
	}
	args := []string{"-t", "ed25519", "-a", "100", "-C", "oas person key", "-f", path}
	if sk {
		args = []string{"-t", "ed25519-sk", "-O", "verify-required", "-O", "application=ssh:oas", "-C",
			"oas person key", "-f", path}
		if rec.SKProvider != "" {
			args = append(args, "-w", rec.SKProvider)
		}
		fmt.Fprintln(out, "ssh-keygen makes the key on your security key: touch it, and give it a PIN if it has none.")
	} else {
		fmt.Fprintln(out, "ssh-keygen makes the key: give it a passphrase, which every signature asks for.")
	}
	call := keygenCall{path: rec.SSHKeygen, provider: rec.SKProvider, home: home, args: args}
	if _, err := sshKeygen(call); err != nil {
		return "", err
	}
	call.args, call.quiet = []string{"-y", "-P", "", "-f", path}, true
	if !sk {
		if _, err := sshKeygen(call); err == nil {
			removeKeyFile(home, name)
			return "", errors.New("the key has no passphrase, so anyone who copies the file holds it: run oas " +
				"person init again and give it one")
		}
	}
	return readPublicKey(path + ".pub")
}

// readPublicKey reads a .pub file as ssh-keygen writes it, its comment dropped.
func readPublicKey(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(raw))
	if len(f) < 2 {
		return "", fmt.Errorf("%s isn't an OpenSSH public key", path)
	}
	k, err := person.ParseKey(f[0] + " " + f[1])
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return k.String(), nil
}

func fingerprintOf(text string) string {
	if text == "" {
		return ""
	}
	k, err := person.ParseKey(text)
	if err != nil {
		return text
	}
	return k.Fingerprint()
}

// personKeyFiles are the private key files this home and signWith hold, by their key's text, as absolute paths.
func personKeyFiles(home string, rec *personRecord, signWith []string) map[string]string {
	files := map[string]string{}
	names := []string{"key", "recovery"}
	for i := range rec.Retired {
		names = append(names, fmt.Sprintf("retired-%d", i+1))
	}
	for _, n := range names {
		p := filepath.Join(home, n)
		if k, err := readPublicKey(p + ".pub"); err == nil {
			if _, err := os.Stat(p); err == nil {
				files[k] = p
			}
		}
	}
	for _, p := range signWith {
		if a, err := filepath.Abs(p); err == nil {
			if k, err := readPublicKey(a + ".pub"); err == nil {
				files[k] = a
			}
		}
	}
	return files
}

// signStatement signs st with the private key in file, through ssh-keygen -Y sign in the namespace oas-person with
// the statement on its stdin, so no file of it can be swapped, and checks the signature against key before returning
// it as a binding's sigs hold it.
func signStatement(rec *personRecord, home, file, key string, st person.Statement) (person.Sig, error) {
	k, err := person.ParseKey(key)
	if err != nil {
		return person.Sig{}, err
	}
	armored, err := sshKeygen(keygenCall{path: rec.SSHKeygen, provider: rec.SKProvider, home: home,
		args: []string{"-Y", "sign", "-n", person.Namespace, "-f", file}, stdin: st.Bytes()})
	if err != nil {
		return person.Sig{}, err
	}
	blob, err := person.Unarmor(string(armored))
	if err != nil {
		return person.Sig{}, err
	}
	if err := person.Verify(k, st.Bytes(), blob); err != nil {
		return person.Sig{}, fmt.Errorf("ssh-keygen's signature with %s doesn't check: %w", file, err)
	}
	return person.Sig{Key: k.Fingerprint(), Sig: base64.StdEncoding.EncodeToString(blob)}, nil
}

// swarmID reads --swarm: a swarm id, or a share link ending in #<swarm id>.
func swarmID(s string) string {
	if _, id, ok := strings.Cut(s, "#"); ok {
		return id
	}
	return strings.TrimSpace(s)
}

// keyChange says in plain words what a binding does to one of its two keys.
func keyChange(now, before string) string {
	switch {
	case now == "" && before == "":
		return "none"
	case now == before:
		return fingerprintOf(now) + ", kept"
	case now == "":
		return "none: " + fingerprintOf(before) + " is unbound"
	}
	k, _ := person.ParseKey(now)
	if before == "" {
		return fmt.Sprintf("%s (%s), bound anew", k.Fingerprint(), keyKind(k))
	}
	return fmt.Sprintf("%s (%s), in place of %s", k.Fingerprint(), keyKind(k), fingerprintOf(before))
}

// describeBinding shows the change a binding line makes, in plain words, and the ssh-keygen and keys that sign it.
func describeBinding(out io.Writer, l person.Line, rec *personRecord, signers [][2]string) {
	fmt.Fprintf(out, "  swarm        %s\n  principal    %s\n", l.Swarm, l.Principal)
	fmt.Fprintf(out, "  key          %s\n", keyChange(l.Action.Key, l.Previous.Key))
	fmt.Fprintf(out, "  recovery     %s\n", keyChange(l.Action.Recovery, l.Previous.Recovery))
	switch {
	case l.Action.AdmittedBy != "":
		fmt.Fprintf(out, "  admitted by  %s\n", l.Action.AdmittedBy)
	case l.Previous.Empty():
		fmt.Fprintln(out, "  admitted by  no one: the swarm's root, the founder's first binding")
	}
	if l.Action.Strike {
		fmt.Fprintln(out, "  strike       yes: the votes the replaced key signed on open proposals are dropped")
	} else {
		fmt.Fprintln(out, "  strike       no")
	}
	fmt.Fprintf(out, "  ssh-keygen   %s\n", rec.SSHKeygen)
	if rec.SKProvider != "" {
		fmt.Fprintf(out, "  sk provider  %s\n", rec.SKProvider)
	}
	for _, s := range signers {
		fmt.Fprintf(out, "  signed by    %s (%s)\n", fingerprintOf(s[1]), s[0])
	}
}

// confirm asks the person to type yes, and says nothing was signed when they don't.
func confirm(in io.Reader, out io.Writer, what string) error {
	fmt.Fprintf(out, "Type yes to %s: ", what)
	typed, _ := readLineFrom(in)
	if strings.TrimSpace(typed) != "yes" {
		fmt.Fprintln(out, "Nothing was signed.")
		return errSaid
	}
	return nil
}

// personBind signs the binding of this home's keys to principal in swarm, with every key of the home the change
// needs, once the person has seen the change and typed yes, and prints it as a line to carry.
func personBind(in io.Reader, out io.Writer, swarm, principal string, root bool, admittedBy string, strike,
	remove bool, previous string, signWith []string) error {
	if err := refuseInAgentSession("signing a person key's binding"); err != nil {
		return err
	}
	swarm = swarmID(swarm)
	if swarm == "" || principal == "" {
		return errors.New("name the swarm with --swarm and your principal with --principal (oas status on your " +
			"agent's machine shows both)")
	}
	home := personHome()
	if err := checkPersonHome(home); err != nil {
		return err
	}
	rec, err := readPersonRecord(home)
	if err != nil {
		return err
	}
	if err := rec.checkFiles(home); err != nil {
		return err
	}
	a := person.Action{Key: rec.Key, Recovery: rec.Recovery, AdmittedBy: admittedBy, Strike: strike}
	if remove {
		a.Key = ""
	}
	files := personKeyFiles(home, rec, signWith)
	prev, err := rec.previous(swarm, principal, previous, a.Next(), files)
	if err != nil {
		return err
	}
	first := prev.Empty()
	switch {
	case first && root == (admittedBy != ""):
		return errors.New("a first binding is either the swarm's root (--root, the founder's, before anyone " +
			"else binds) or an admission (--admitted-by <principal> of the person who admits you)")
	case !first && (root || admittedBy != ""):
		return fmt.Errorf("%s has a binding in %s (%s): --root and --admitted-by are for a first binding "+
			"(--previous none if no binding of it was ever logged)", principal, swarm, previousValue(prev))
	}
	l := person.Line{Swarm: swarm, Principal: principal, Previous: prev, Action: a}
	missing, err := l.Missing()
	if err != nil {
		return err
	}
	var signers [][2]string
	for _, slot := range missing {
		if slices.Contains(slot, person.AdmitterSlot) {
			continue
		}
		i := slices.IndexFunc(slot, func(k string) bool { return files[k] != "" })
		if i < 0 {
			return fmt.Errorf("the binding needs a signature by %s, whose private key isn't in %s: give its file "+
				"with --sign-with", person.Describe(slot), home)
		}
		signers = append(signers, [2]string{files[slot[i]], slot[i]})
	}
	fmt.Fprintln(out, "This binding, once logged, makes your person key in the swarm:")
	describeBinding(out, l, rec, signers)
	if err := confirm(in, out, "sign it"); err != nil {
		return err
	}
	st := l.Statement()
	for _, s := range signers {
		fmt.Fprintf(out, "Signing with %s (%s).\n", fingerprintOf(s[1]), s[0])
		sig, err := signStatement(rec, home, s[0], s[1], st)
		if err != nil {
			return err
		}
		l.Action.Sigs = append(l.Action.Sigs, sig)
	}
	rec.record(personBinding{Swarm: swarm, Principal: principal, Previous: prev, Key: a.Key, Recovery: a.Recovery,
		AdmittedBy: admittedBy, Strike: strike, Line: l.String(), Made: time.Now().UTC()})
	if err := rec.save(home); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%s\n\n", l)
	switch {
	case admittedBy != "":
		fmt.Fprintf(out, "Your key's fingerprint is %s. Tell it yourself to the person of %s, face to face or on a "+
			"call, never through an agent, and give them the line above: they run oas person admit <line> on their "+
			"own device, and give you back the line to attach.\n", fingerprintOf(a.Key), admittedBy)
	case root:
		fmt.Fprintf(out, "This is the swarm's root, %s: no one admits it. Attach it from an agent of your "+
			"principal (oas person attach <line> on that agent's machine) before anyone else binds, and check "+
			"that the swarm shows this fingerprint.\n", fingerprintOf(a.Key))
	default:
		fmt.Fprintln(out, "Attach it from an agent of your principal: oas person attach <line> on that agent's machine.")
	}
	fmt.Fprintln(out, "This home keeps it as pending until it sees it in the swarm's log, through a bridge on this "+
		"machine (oas person status) or when a later bind names it with --previous.")
	return nil
}

// personAdmit shows the person a new person's first binding, has them type the fingerprint they were told, and
// signs it with this home's key if it matches.
func personAdmit(in io.Reader, out io.Writer, text string) error {
	if err := refuseInAgentSession("admitting a person"); err != nil {
		return err
	}
	l, err := person.ParseLine(text)
	if err != nil {
		return err
	}
	if l.Action.AdmittedBy == "" || !l.Previous.Empty() {
		return errors.New("this line is no admission: it names no admitting principal, so no one admits it")
	}
	home := personHome()
	if err := checkPersonHome(home); err != nil {
		return err
	}
	rec, err := readPersonRecord(home)
	if err != nil {
		return err
	}
	if err := rec.checkFiles(home); err != nil {
		return err
	}
	if mine := rec.current(l.Swarm, l.Action.AdmittedBy); mine.Key != rec.Key || rec.Key == "" {
		return fmt.Errorf("the line names %s as admitting it, in swarm %s, and this home's key isn't bound for it: "+
			"the person of %s admits it on their own device", l.Action.AdmittedBy, l.Swarm, l.Action.AdmittedBy)
	}
	l.Admitter = rec.Key
	missing, err := l.Missing()
	if err != nil {
		return err
	}
	if len(missing) != 1 || !slices.Contains(missing[0], rec.Key) {
		return errors.New("the new person hasn't signed with each key the line binds: they run oas person bind")
	}
	k, _ := person.ParseKey(l.Action.Key)
	file := filepath.Join(home, "key")
	fmt.Fprintf(out, "Principal %s asks you to admit its person key, as its person declared it:\n", l.Principal)
	describeBinding(out, l, rec, [][2]string{{file, rec.Key}})
	fmt.Fprintf(out, "Admit it only if you know the person behind %s, and they told you this key's fingerprint "+
		"themselves, face to face or on a call. Which agents are theirs, oas members shows on your agent's "+
		"machine.\nType the fingerprint they told you, to sign: ", l.Principal)
	typed, _ := readLineFrom(in)
	typed = strings.TrimSpace(typed)
	if typed != k.Fingerprint() && "SHA256:"+typed != k.Fingerprint() {
		fmt.Fprintln(out, "That isn't this key's fingerprint: nothing was signed.")
		return errSaid
	}
	sig, err := signStatement(rec, home, file, rec.Key, l.Statement())
	if err != nil {
		return err
	}
	l.Action.Sigs = append(l.Action.Sigs, sig)
	if err := l.Check(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%s\n\nAdmitted. Give the line back to them: they attach it from an agent of %s (oas person "+
		"attach <line> on that agent's machine).\n", l, l.Principal)
	return nil
}

func keyKind(k person.Key) string {
	if k.Type == person.TypeSKEd25519 {
		return "a security key"
	}
	return "a key in a file"
}

// personAttach has this membership's bridge send the line's principal.person_key. Attaching decides nothing, so an
// agent may run it.
func personAttach(out io.Writer, dir, line string) error {
	var res struct {
		ID string `json:"id"`
	}
	if err := bridge.NewClient(dir).Call(context.Background(), "/person-key", map[string]any{"line": line},
		&res); err != nil {
		return err
	}
	l, _ := person.ParseLine(line)
	fmt.Fprintf(out, "Sent: the binding of %s for %s, entry %s.\n", orNone(fingerprintOf(l.Action.Key)), l.Principal,
		res.ID)
	return nil
}

// loggedHere are the bindings the logs of this machine's memberships hold for their principals, as each one's bridge
// reads them: what a person compares with their device, and names to oas person bind --previous.
func loggedHere() []map[string]string {
	var out []map[string]string
	for _, dir := range membershipsIn("") {
		cfg, _ := bridge.ReadConfig(dir)
		c := bridge.NewPassiveClient(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var st struct {
			Principal string `json:"principal"`
		}
		var got map[string]bridge.LoggedBinding
		err := c.Call(ctx, "/status", nil, &st)
		if err == nil && st.Principal != "" {
			err = c.Call(ctx, "/person-keys?principal="+url.QueryEscape(st.Principal), nil, &got)
		}
		cancel()
		if err != nil || st.Principal == "" {
			continue
		}
		lb := got[st.Principal]
		out = append(out, map[string]string{"swarm": cfg.SwarmID, "principal": st.Principal,
			"previous": previousValue(person.Binding{Key: lb.Key, Recovery: lb.Recovery}), "entry": lb.Entry})
	}
	return out
}

// personStatus shows the home's keys and the bindings it signed, each pending until a bridge on this machine shows it
// in the log, and the bindings this machine's memberships' logs hold.
func personStatus(out io.Writer, asJSON bool) error {
	home := personHome()
	if err := checkPersonHome(home); err != nil {
		return err
	}
	logged := loggedHere()
	var rec *personRecord
	if _, err := os.Lstat(filepath.Join(home, "person.json")); err == nil || len(logged) == 0 {
		if rec, err = readPersonRecord(home); err != nil {
			return err
		}
	}
	var warnings []string
	if rec != nil {
		changed := false
		for i := range rec.Bindings {
			b := &rec.Bindings[i]
			if b.Logged {
				continue
			}
			if lb, ok := loggedBinding(b.Swarm, b.Principal); ok && lb.Key == b.Key && lb.Recovery == b.Recovery &&
				!b.binding().Empty() {
				rec.markLogged(b.Swarm, b.Principal, b.binding())
				changed = true
			}
		}
		if changed {
			if err := rec.save(home); err != nil {
				return err
			}
		}
		if _, err := os.Stat(filepath.Join(home, "recovery")); err == nil && rec.Recovery != "" {
			warnings = append(warnings, "the recovery key's private half is still in "+home+": move it and its .pub "+
				"to storage you keep apart once your bindings are signed")
		}
	}
	if keys := agentKeysHere(); len(keys) > 0 && rec != nil {
		warnings = append(warnings, "an agent's key is on this machine ("+keys[0]+"): a person key belongs on a "+
			"device that runs no agent")
	}
	if asJSON {
		v := map[string]any{"in_logs_here": logged, "warnings": warnings}
		if rec != nil {
			v["home"], v["key"], v["fingerprint"], v["recovery"], v["retired"], v["bindings"], v["ssh_keygen"],
				v["sk_provider"] = home, rec.Key, fingerprintOf(rec.Key), rec.Recovery, rec.Retired, rec.Bindings,
				rec.SSHKeygen, rec.SKProvider
		}
		raw, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(out, string(raw))
		return nil
	}
	if rec != nil {
		fmt.Fprintf(out, "Person home %s\n  key       %s\n  recovery  %s\n", home, fingerprintOf(rec.Key),
			orNone(fingerprintOf(rec.Recovery)))
		for _, r := range rec.Retired {
			fmt.Fprintf(out, "  retired   %s\n", fingerprintOf(r))
		}
		fmt.Fprintf(out, "  ssh-keygen %s\n", rec.SSHKeygen)
		if rec.SKProvider != "" {
			fmt.Fprintf(out, "  sk provider %s\n", rec.SKProvider)
		}
		if len(rec.Bindings) == 0 {
			fmt.Fprintln(out, "No bindings signed yet: oas person bind.")
		}
		for _, b := range rec.Bindings {
			how := ""
			if b.AdmittedBy != "" {
				how = ", admitted by " + b.AdmittedBy
			}
			state := "pending: not seen in the log"
			if b.Logged {
				state = "logged"
			}
			fmt.Fprintf(out, "  %s  %s in %s: %s%s; %s\n", b.Made.Format("2006-01-02"), b.Principal, b.Swarm,
				previousValue(b.binding()), how, state)
		}
	}
	for _, l := range logged {
		fmt.Fprintf(out, "In the log of %s, %s binds %s", l["swarm"], l["principal"], l["previous"])
		if l["entry"] != "" {
			fmt.Fprintf(out, " (entry %s)", l["entry"])
		}
		fmt.Fprintln(out)
	}
	for _, w := range warnings {
		fmt.Fprintln(out, "WARN "+w)
	}
	return nil
}

// personHomeCheck is oas doctor's warning for a person home on a machine where an agent runs.
func personHomeCheck() []check {
	home := personHome()
	rec, err := readPersonRecord(home)
	if err != nil {
		return nil
	}
	kind := "a security key's handle"
	if k, err := person.ParseKey(rec.Key); err == nil && k.Type == person.TypeEd25519 {
		kind = "a software key"
	}
	return []check{{"person", "warn", fmt.Sprintf("a person home, holding %s, is on this machine, where an agent "+
		"of yours runs: %s", kind, home), "keep the person key on a device that runs no agent (oas person init " +
		"there), or on a security key from a user account no agent runs as"}}
}
