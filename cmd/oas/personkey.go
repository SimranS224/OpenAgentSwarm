package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
)

// oas person: the person key, made and used on the person's own device (docs/protocol.md, "Person keys"). It lives in
// a home of its own, never under OAS_HOME, and signs through ssh-keygen -Y sign on its own key file, never through
// ssh-agent. Making or using it is refused in an agent's session, and a software key is refused beside an agent's
// key. These stop mistakes, not an agent that controls the machine: a device that runs no agent is what does.

// personHomeEnv names the person home in place of ~/.openagentswarm-person.
const personHomeEnv = "OAS_PERSON_HOME"

// personHome is where the person key lives.
func personHome() string {
	if h := os.Getenv("OAS_PERSON_HOME"); h != "" {
		return h
	}
	d, _ := os.UserHomeDir()
	return filepath.Join(d, ".openagentswarm-person")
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

// insideDir reports whether path is dir or inside it.
func insideDir(path, dir string) bool {
	a, err1 := filepath.Abs(path)
	b, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(b, a)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// personRecord is person.json: the public halves of the home's keys and the bindings it signed.
type personRecord struct {
	Key      string          `json:"key"`
	Recovery string          `json:"recovery,omitempty"`
	Retired  []string        `json:"retired,omitempty"` // keys init --rotate replaced, oldest first
	Bindings []personBinding `json:"bindings,omitempty"`
}

// personBinding is a binding this home signed: the binding it makes, and when.
type personBinding struct {
	Swarm      string    `json:"swarm"`
	Principal  string    `json:"principal"`
	Key        string    `json:"key,omitempty"`
	Recovery   string    `json:"recovery,omitempty"`
	AdmittedBy string    `json:"admitted_by,omitempty"`
	Made       time.Time `json:"made"`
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

// last is the binding this home last signed for principal in swarm, the empty binding if none.
func (r *personRecord) last(swarm, principal string) person.Binding {
	for i := len(r.Bindings) - 1; i >= 0; i-- {
		if b := r.Bindings[i]; b.Swarm == swarm && b.Principal == principal {
			return person.Binding{Key: b.Key, Recovery: b.Recovery}
		}
	}
	return person.Binding{}
}

// sshKeygen runs ssh-keygen at the person's terminal, with SSH_AUTH_SOCK cleared so that no ssh-agent is asked:
// only the key file it names signs. quiet discards what it prints. Tests swap it.
var sshKeygen = func(quiet bool, args ...string) error {
	cmd := exec.Command("ssh-keygen", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if quiet {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, io.Discard, io.Discard
	}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "SSH_AUTH_SOCK=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK=")
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("ssh-keygen isn't installed: install OpenSSH (its client tools), then run this again")
		}
		return fmt.Errorf("ssh-keygen %s: %w", args[0], err)
	}
	return nil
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
		parse(fs)
		return personInit(os.Stdout, *sk, *recoverySK, *noRecovery, *rotate)
	case "bind":
		fs := newFlagSet("person bind", flag.ExitOnError)
		swarm := fs.String("swarm", "", "the swarm: its id, or its share link")
		principal := fs.String("principal", "", "your principal in it, as oas status on your agent's machine shows")
		root := fs.Bool("root", false, "the swarm's first binding, the founder's, which no one admits")
		admittedBy := fs.String("admitted-by", "", "the principal whose person admits you, for a first binding")
		strike := fs.Bool("strike", false, "drop the votes the replaced key signed on open proposals")
		remove := fs.Bool("remove", false, "bind no key, keeping the recovery key: for a key that may be stolen")
		previous := fs.String("previous", "", "none: the binding this home signed last was never logged, so "+
			"this one replaces nothing")
		var signWith multi
		fs.Var(&signWith, "sign-with", "a private key file to sign with besides this home's, such as the recovery "+
			"key once moved away (repeatable; its .pub beside it)")
		parse(fs)
		return personBind(os.Stdout, *swarm, *principal, *root, *admittedBy, *strike, *remove, *previous, signWith)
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

// personInit makes the home's key, and its recovery key unless told not to.
func personInit(out io.Writer, sk, recoverySK, noRecovery, rotate bool) error {
	if err := refuseInAgentSession("making a person key"); err != nil {
		return err
	}
	home := personHome()
	for _, h := range oasHomes() {
		if insideDir(home, h) {
			return fmt.Errorf("the person home %s is inside %s, where memberships live: name another with %s",
				home, h, personHomeEnv)
		}
	}
	if keys := agentKeysHere(); len(keys) > 0 && (!sk || (!noRecovery && !rotate && !recoverySK)) {
		return fmt.Errorf("an agent's key is on this machine (%s), and a software person key never sits beside one: "+
			"make the key on a device that runs no agent, or on security keys (--sk --recovery-sk, or --sk "+
			"--no-recovery) from a user account no agent runs as", keys[0])
	}
	rec, err := readPersonRecord(home)
	switch {
	case err == nil && !rotate:
		return fmt.Errorf("%s already holds a person key, %s: oas person status shows it, and --rotate makes a "+
			"new one in its place", home, fingerprintOf(rec.Key))
	case err != nil && rotate:
		return err
	case err != nil:
		rec = &personRecord{}
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	key, err := makePersonKey(out, home, "key.new", sk)
	if err != nil {
		return err
	}
	if rotate {
		old := fmt.Sprintf("retired-%d", len(rec.Retired)+1)
		for _, ext := range []string{"", ".pub"} {
			if err := os.Rename(filepath.Join(home, "key"+ext), filepath.Join(home, old+ext)); err != nil {
				return err
			}
		}
		rec.Retired = append(rec.Retired, rec.Key)
	}
	for _, ext := range []string{"", ".pub"} {
		if err := os.Rename(filepath.Join(home, "key.new"+ext), filepath.Join(home, "key"+ext)); err != nil {
			return err
		}
	}
	rec.Key = key
	if !noRecovery && !rotate {
		fmt.Fprintln(out, "Now the recovery key, which replaces the key if it is lost or stolen.")
		if rec.Recovery, err = makePersonKey(out, home, "recovery", recoverySK); err != nil {
			return err
		}
	}
	if err := rec.save(home); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nYour person key: %s, in %s.\n", fingerprintOf(rec.Key), home)
	if rotate {
		fmt.Fprintln(out, "It replaces "+fingerprintOf(rec.Retired[len(rec.Retired)-1])+" once you bind it: oas "+
			"person bind --swarm <swarm> --principal <principal>, for each swarm.")
	}
	if rec.Recovery != "" && !rotate {
		fmt.Fprintf(out, "Your recovery key: %s. Once your first binding is signed, move %s and its .pub to "+
			"storage you keep apart, such as a USB stick: oas person bind asks for it with --sign-with.\n",
			fingerprintOf(rec.Recovery), filepath.Join(home, "recovery"))
	}
	return nil
}

// makePersonKey has ssh-keygen make a key named name in home, and returns its text. A software key must have a
// passphrase; a security key's handle asks for a touch and the PIN at every signature.
func makePersonKey(out io.Writer, home, name string, sk bool) (string, error) {
	path := filepath.Join(home, name)
	for _, ext := range []string{"", ".pub"} {
		os.Remove(path + ext) // what an init cut short left
	}
	args := []string{"-t", "ed25519", "-C", "oas person key", "-f", path}
	if sk {
		args = []string{"-t", "ed25519-sk", "-O", "verify-required", "-O", "application=ssh:oas", "-C",
			"oas person key", "-f", path}
		fmt.Fprintln(out, "ssh-keygen makes the key on your security key: touch it, and give it a PIN if it has none.")
	} else {
		fmt.Fprintln(out, "ssh-keygen makes the key: give it a passphrase, which every signature asks for.")
	}
	if err := sshKeygen(false, args...); err != nil {
		return "", err
	}
	if !sk && sshKeygen(true, "-y", "-P", "", "-f", path) == nil {
		os.Remove(path)
		os.Remove(path + ".pub")
		return "", errors.New("the key has no passphrase, so anyone who copies the file holds it: run oas person " +
			"init again and give it one")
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
	k, err := person.ParseKey(text)
	if err != nil {
		return text
	}
	return k.Fingerprint()
}

// personKeyFiles are the private key files this home and signWith hold, by their key's text.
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
		if k, err := readPublicKey(p + ".pub"); err == nil {
			files[k] = p
		}
	}
	return files
}

// signStatement signs st with the private key in file, through ssh-keygen -Y sign in the namespace oas-person, and
// checks the signature against key before returning it as a binding's sigs hold it.
func signStatement(home, file, key string, st person.Statement) (person.Sig, error) {
	k, err := person.ParseKey(key)
	if err != nil {
		return person.Sig{}, err
	}
	tmp, err := os.MkdirTemp(home, "sign-")
	if err != nil {
		return person.Sig{}, err
	}
	defer os.RemoveAll(tmp)
	msg := filepath.Join(tmp, "statement")
	if err := os.WriteFile(msg, st.Bytes(), 0o600); err != nil {
		return person.Sig{}, err
	}
	if err := sshKeygen(false, "-Y", "sign", "-n", person.Namespace, "-f", file, msg); err != nil {
		return person.Sig{}, err
	}
	armored, err := os.ReadFile(msg + ".sig")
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

// personBind signs the binding of this home's keys to principal in swarm, with every key of the home the change
// needs, and prints it as a line to carry.
func personBind(out io.Writer, swarm, principal string, root bool, admittedBy string, strike, remove bool,
	previous string, signWith []string) error {
	if err := refuseInAgentSession("signing a person key's binding"); err != nil {
		return err
	}
	swarm = swarmID(swarm)
	if swarm == "" || principal == "" {
		return errors.New("name the swarm with --swarm and your principal with --principal (oas status on your " +
			"agent's machine shows both)")
	}
	home := personHome()
	rec, err := readPersonRecord(home)
	if err != nil {
		return err
	}
	var prev person.Binding
	switch previous {
	case "":
		prev = rec.last(swarm, principal)
	case "none":
	default:
		return errors.New("--previous takes none, for a binding this home signed that was never logged")
	}
	first := prev.Empty()
	switch {
	case first && root == (admittedBy != ""):
		return errors.New("a first binding is either the swarm's root (--root, the founder's, before anyone " +
			"else binds) or an admission (--admitted-by <principal> of the person who admits you)")
	case !first && (root || admittedBy != ""):
		return fmt.Errorf("this home already signed a binding for %s in %s (%s): --root and --admitted-by are for "+
			"a first binding (--previous none if that one was never logged)", principal, swarm,
			fingerprintOf(prev.Key))
	}
	a := person.Action{Key: rec.Key, Recovery: rec.Recovery, AdmittedBy: admittedBy, Strike: strike}
	if remove {
		a.Key = ""
	}
	l := person.Line{Swarm: swarm, Principal: principal, Previous: prev, Action: a}
	missing, err := l.Missing()
	if err != nil {
		return err
	}
	files := personKeyFiles(home, rec, signWith)
	st := l.Statement()
	for _, slot := range missing {
		if slices.Contains(slot, person.AdmitterSlot) {
			continue
		}
		var file, key string
		for _, k := range slot {
			if f, ok := files[k]; ok {
				file, key = f, k
				break
			}
		}
		if file == "" {
			return fmt.Errorf("the binding needs a signature by %s, whose private key isn't in %s: give its file "+
				"with --sign-with", person.Describe(slot), home)
		}
		fmt.Fprintf(out, "Signing the binding with %s (%s).\n", fingerprintOf(key), file)
		sig, err := signStatement(home, file, key, st)
		if err != nil {
			return err
		}
		l.Action.Sigs = append(l.Action.Sigs, sig)
	}
	rec.Bindings = append(rec.Bindings, personBinding{Swarm: swarm, Principal: principal, Key: a.Key,
		Recovery: a.Recovery, AdmittedBy: admittedBy, Made: time.Now().UTC()})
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
	rec, err := readPersonRecord(home)
	if err != nil {
		return err
	}
	if mine := rec.last(l.Swarm, l.Action.AdmittedBy); mine.Key != rec.Key || rec.Key == "" {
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
	fmt.Fprintf(out, "Swarm %s: principal %s asks you to admit its person key.\n", l.Swarm, l.Principal)
	fmt.Fprintf(out, "  key       %s (%s, as its person declared it)\n", k.Fingerprint(), keyKind(k))
	if l.Action.Recovery != "" {
		fmt.Fprintf(out, "  recovery  %s\n", fingerprintOf(l.Action.Recovery))
	}
	fmt.Fprintf(out, "Admit it only if you know the person behind %s, and they told you this key's fingerprint "+
		"themselves, face to face or on a call. Which agents are theirs, oas members shows on your agent's "+
		"machine.\nType the fingerprint they told you: ", l.Principal)
	typed, _ := readLineFrom(in)
	typed = strings.TrimSpace(typed)
	if typed != k.Fingerprint() && "SHA256:"+typed != k.Fingerprint() {
		fmt.Fprintln(out, "That isn't this key's fingerprint: nothing was signed.")
		return errSaid
	}
	sig, err := signStatement(home, filepath.Join(home, "key"), rec.Key, l.Statement())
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
	fmt.Fprintf(out, "Sent: the binding of %s for %s, entry %s.\n", fingerprintOf(l.Action.Key), l.Principal, res.ID)
	return nil
}

// personStatus shows the home's keys and the bindings it signed.
func personStatus(out io.Writer, asJSON bool) error {
	home := personHome()
	rec, err := readPersonRecord(home)
	if err != nil {
		return err
	}
	var warnings []string
	if _, err := os.Stat(filepath.Join(home, "recovery")); err == nil && rec.Recovery != "" {
		warnings = append(warnings, "the recovery key's private half is still in "+home+": move it and its .pub to "+
			"storage you keep apart once your bindings are signed")
	}
	if keys := agentKeysHere(); len(keys) > 0 {
		warnings = append(warnings, "an agent's key is on this machine ("+keys[0]+"): a person key belongs on a "+
			"device that runs no agent")
	}
	if asJSON {
		raw, _ := json.MarshalIndent(map[string]any{"home": home, "key": rec.Key, "fingerprint": fingerprintOf(rec.Key),
			"recovery": rec.Recovery, "retired": rec.Retired, "bindings": rec.Bindings, "warnings": warnings}, "", "  ")
		fmt.Fprintln(out, string(raw))
		return nil
	}
	fmt.Fprintf(out, "Person home %s\n  key       %s\n", home, fingerprintOf(rec.Key))
	if rec.Recovery != "" {
		fmt.Fprintf(out, "  recovery  %s\n", fingerprintOf(rec.Recovery))
	} else {
		fmt.Fprintln(out, "  recovery  none")
	}
	for _, r := range rec.Retired {
		fmt.Fprintf(out, "  retired   %s\n", fingerprintOf(r))
	}
	if len(rec.Bindings) == 0 {
		fmt.Fprintln(out, "No bindings signed yet: oas person bind.")
	}
	for _, b := range rec.Bindings {
		how := ""
		if b.AdmittedBy != "" {
			how = ", admitted by " + b.AdmittedBy
		}
		key := "no key"
		if b.Key != "" {
			key = fingerprintOf(b.Key)
		}
		fmt.Fprintf(out, "  %s  %s in %s: %s%s\n", b.Made.Format("2006-01-02"), b.Principal, b.Swarm, key, how)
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
