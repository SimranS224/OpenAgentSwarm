package person_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
)

func readVectors(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(vectorRoot, "person", name))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors json.RawMessage `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(f.Vectors, into); err != nil {
		t.Fatal(err)
	}
}

// TestPersonVectors checks every person vector from the files' bytes.
func TestPersonVectors(t *testing.T) {
	var keys []keyVector
	readVectors(t, "keys.json", &keys)
	for _, v := range keys {
		k, err := person.ParseKey(v.Text)
		if (err == nil) != v.Valid {
			t.Errorf("key %q: valid %v, the vector says %v (%v)", v.Name, err == nil, v.Valid, err)
			continue
		}
		if err == nil && (k.Type != v.Type || hex.EncodeToString([]byte(k.App)) != v.ApplicationHex ||
			k.Fingerprint() != v.Fingerprint || k.String() != v.Text) {
			t.Errorf("key %q: read as %s %q %s", v.Name, k.Type, k.App, k.Fingerprint())
		}
	}
	var sigs []sigVector
	readVectors(t, "sshsig.json", &sigs)
	for _, v := range sigs {
		k, err := person.ParseKey(v.Key)
		if err != nil {
			if v.Valid {
				t.Errorf("signature %q: its key is refused: %v", v.Name, err)
			}
			continue
		}
		err = person.VerifyBase64(k, []byte(v.Message), v.Signature)
		if (err == nil) != v.Valid {
			t.Errorf("signature %q: valid %v, the vector says %v (%v)", v.Name, err == nil, v.Valid, err)
		}
	}
	var sts []statementVector
	readVectors(t, "statements.json", &sts)
	for _, v := range sts {
		raw, _ := json.Marshal(v.Fields)
		var st person.Statement
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		if got := string(st.Bytes()); got != v.Bytes {
			t.Errorf("statement %q: %s, the vector says %s", v.Name, got, v.Bytes)
		}
	}
	var binds []bindingVector
	readVectors(t, "bindings.json", &binds)
	for _, v := range binds {
		err := person.Check(v.Swarm, v.Principal, v.Previous, v.Action, v.Admitter)
		if (err == nil) != v.Valid {
			t.Errorf("binding %q: valid %v, the vector says %v (%v)", v.Name, err == nil, v.Valid, err)
		}
	}
	var acts []actionVector
	readVectors(t, "actions.json", &acts)
	for _, v := range acts {
		raw, err := hex.DecodeString(v.JSONHex)
		if err != nil || (v.JSON == nil) == (v.JSONHex == "") {
			t.Fatalf("action %q: its text is json or json_hex, one of them", v.Name)
		}
		if v.JSON != nil {
			raw = []byte(*v.JSON)
		}
		a, err := person.DecodeAction(raw)
		if (err == nil) != v.Valid {
			t.Errorf("action %q: valid %v, the vector says %v (%v)", v.Name, err == nil, v.Valid, err)
			continue
		}
		if err == nil && (a.Kind != v.Action["oas"] || a.Key != v.Action["key"] || a.Strike != v.Action["strike"] ||
			a.Recovery != v.Action["recovery"] || a.AdmittedBy != v.Action["admitted_by"] ||
			len(a.Sigs) != len(v.Action["sigs"].([]any))) {
			t.Errorf("action %q: read as %+v", v.Name, a)
		}
	}
	var lines []lineVector
	readVectors(t, "lines.json", &lines)
	for _, v := range lines {
		l, err := person.ParseLine(v.Text)
		if (err == nil) != v.Valid {
			t.Errorf("line %q: valid %v, the vector says %v (%v)", v.Name, err == nil, v.Valid, err)
			continue
		}
		if err == nil && (l.Swarm != v.Line["swarm"] || l.Principal != v.Line["principal"] ||
			l.Admitter != v.Line["admitter"] || l.Action.Key != v.Line["action"].(map[string]any)["key"]) {
			t.Errorf("line %q: read as %+v", v.Name, l)
		}
	}
	if len(keys) < 10 || len(sigs) < 20 || len(sts) < 5 || len(binds) < 20 || len(acts) < 20 || len(lines) < 20 {
		t.Fatalf("%d keys, %d signatures, %d statements, %d bindings: the files are short", len(keys), len(sigs),
			len(sts), len(binds))
	}
}

// openssh runs ssh-keygen's checks where it is installed.
type openssh struct {
	t    *testing.T
	path string
	dir  string
	sk   bool // its build reads security keys' signatures
}

func newOpenSSH(t *testing.T) *openssh {
	path, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen here")
	}
	o := &openssh{t: t, path: path, dir: t.TempDir()}
	s := persontest.SK(persontest.Seed("probe"), "ssh:")
	o.sk = true
	if ok, out := o.verify(s.Key.String(), []byte("probe"), s.Sign([]byte("probe"), persontest.Opts{})); !ok {
		t.Logf("this ssh-keygen doesn't verify a security key's signature, so those are checked here only: %s", out)
		o.sk = false
	}
	return o
}

// verify runs ssh-keygen -Y verify -n oas-person on blob as the signature of msg by the key whose text is key, from an
// allowed_signers file naming that key alone.
func (o *openssh) verify(key string, msg, blob []byte) (bool, string) {
	allowed := filepath.Join(o.dir, "allowed_signers")
	sig := filepath.Join(o.dir, "msg.sig")
	if err := os.WriteFile(allowed, []byte("person "+key+"\n"), 0o644); err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(sig, []byte(person.Armor(blob)), 0o644); err != nil {
		o.t.Fatal(err)
	}
	cmd := exec.Command(o.path, "-Y", "verify", "-f", allowed, "-I", "person", "-n", person.Namespace, "-s", sig)
	cmd.Stdin = bytes.NewReader(msg)
	out, err := cmd.CombinedOutput()
	return err == nil, strings.TrimSpace(string(out))
}

// TestOpenSSHTakesWhatPersonAccepts runs ssh-keygen -Y verify on every signature vector, which must take each one
// this package accepts and agree with the vector's openssh field on the rest, and ssh-keygen -l on every valid key.
func TestOpenSSHTakesWhatPersonAccepts(t *testing.T) {
	o := newOpenSSH(t)
	var sigs []sigVector
	readVectors(t, "sshsig.json", &sigs)
	checked := 0
	for _, v := range sigs {
		if strings.HasPrefix(v.Key, person.TypeSKEd25519+" ") && !o.sk {
			continue
		}
		blob, _ := base64.StdEncoding.DecodeString(v.Signature)
		ok, out := o.verify(v.Key, []byte(v.Message), blob)
		if v.OpenSSH == nil {
			t.Logf("%q: this ssh-keygen says %v", v.Name, ok)
		}
		if v.Valid && !ok {
			t.Errorf("%q: person accepts it, ssh-keygen doesn't: %s", v.Name, out)
		}
		if v.OpenSSH != nil && ok != *v.OpenSSH {
			t.Errorf("%q: ssh-keygen -Y verify says %v, the vector says %v: %s", v.Name, ok, *v.OpenSSH, out)
		}
		checked++
	}
	var keys []keyVector
	readVectors(t, "keys.json", &keys)
	for _, v := range keys {
		if !v.Valid || (v.Type == person.TypeSKEd25519 && !o.sk) {
			continue
		}
		pub := filepath.Join(o.dir, "key.pub")
		if err := os.WriteFile(pub, []byte(v.Text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(o.path, "-l", "-E", "sha256", "-f", pub).CombinedOutput()
		if f := strings.Fields(string(out)); err != nil || len(f) < 2 || f[1] != v.Fingerprint {
			t.Errorf("%q: ssh-keygen -l prints %q (%v), the vector says %s", v.Name, out, err, v.Fingerprint)
		}
	}
	t.Logf("ssh-keygen checked %d of %d signatures", checked, len(sigs))
}

// TestOpenSSHTakesRandomSignatures has ssh-keygen -Y verify every signature this package accepts among random ones:
// statements signed by random keys of both types, under both hashes and random flags and counters, and copies with a
// byte changed.
func TestOpenSSHTakesRandomSignatures(t *testing.T) {
	o := newOpenSSH(t)
	r := rand.New(rand.NewPCG(1, 2))
	n := 40
	if testing.Short() {
		n = 10
	}
	accepted, mutantsAccepted := 0, 0
	for i := range n {
		seed := persontest.Seed(fmt.Sprint("random ", i))
		var s persontest.Signer
		opts := persontest.Opts{Hash: []string{"sha512", "sha256"}[r.IntN(2)]}
		if r.IntN(2) == 0 || !o.sk {
			s = persontest.Ed25519(seed)
		} else {
			s = persontest.SK(seed, "ssh:"+strings.Repeat("x", r.IntN(4)))
			opts.Flags, opts.RawFlags, opts.Counter = byte(r.IntN(256)), true, r.Uint32()
		}
		msg := person.VoteStatement("oas1random", fmt.Sprint("anon:", i), "p-0123456789", "sha256:"+
			strings.Repeat("ab", 32), "goal.set", fmt.Sprint(`"goal `, r.Uint64(), `"`), "yes", r.Uint64N(1<<40)).Bytes()
		blob := s.Sign(msg, opts)
		mutant := bytes.Clone(blob)
		mutant[r.IntN(len(mutant))] ^= byte(1 << r.IntN(8))
		for j, b := range [][]byte{blob, mutant} {
			if person.Verify(s.Key, msg, b) != nil {
				continue
			}
			if ok, out := o.verify(s.Key.String(), msg, b); !ok {
				t.Errorf("signature %d (mutant %v): person accepts it, ssh-keygen doesn't: %s", i, j == 1, out)
			}
			if j == 0 {
				accepted++
			} else {
				mutantsAccepted++
			}
		}
	}
	if accepted == 0 {
		t.Fatal("person accepted none of the random signatures")
	}
	t.Logf("ssh-keygen took all %d signatures person accepted (%d of them mutants)", accepted+mutantsAccepted,
		mutantsAccepted)
}

// TestSmallOrderKeysRefused checks that no encoding of a small-order point is a person key, as crypto/ed25519 takes a
// signature anyone makes under one, and that no signature or binding under one verifies.
func TestSmallOrderKeysRefused(t *testing.T) {
	msg := []byte("oas-person\n{\"anything\":\"at all\"}")
	identity := persontest.SmallOrder[0].Pub
	if !ed25519.Verify(identity, msg, parts(persontest.Forged(person.Key{Type: person.TypeEd25519,
		Pub: identity}))[4][4+len(person.TypeEd25519)+4:]) {
		t.Fatal("crypto/ed25519 refuses the forgery under the identity, so this test checks nothing")
	}
	for _, w := range persontest.SmallOrder {
		for _, typ := range []string{person.TypeEd25519, person.TypeSKEd25519} {
			k := person.Key{Type: typ, Pub: w.Pub, App: "ssh:oas"}
			if typ == person.TypeEd25519 {
				k.App = ""
			}
			if _, err := person.ParseKey(k.String()); err == nil {
				t.Errorf("%s, %s: the key parses", w.Name, typ)
			}
			if _, err := person.ParseKeyBlob(k.Blob()); err == nil {
				t.Errorf("%s, %s: the key's blob parses", w.Name, typ)
			}
			if err := person.Verify(k, msg, persontest.Forged(k)); err == nil {
				t.Errorf("%s, %s: a forged signature verifies", w.Name, typ)
			}
		}
	}
	root := person.Key{Type: person.TypeEd25519, Pub: identity}
	a := person.Action{Kind: person.KindBinding, Key: root.String()}
	a.Sigs = []person.Sig{{Key: root.Fingerprint(), Sig: base64.StdEncoding.EncodeToString(persontest.Forged(root))}}
	if err := person.Check("oas1swarm", "anon:1a2b", person.Binding{}, a, ""); err == nil {
		t.Fatal("a root binding of the identity, its signature forged, checks")
	}
	for i := range 64 {
		s := persontest.Ed25519(persontest.Seed(fmt.Sprint("a key ", i)))
		if _, err := person.ParseKey(s.Key.String()); err != nil {
			t.Fatalf("a generated key is refused: %v", err)
		}
	}
}

func TestParseKeyRoundTrips(t *testing.T) {
	for _, s := range []persontest.Signer{alice, carolSK, carolApp} {
		k, err := person.ParseKey(s.Key.String())
		if err != nil || !k.Equal(s.Key) || k.String() != s.Key.String() {
			t.Fatalf("%s: %v", s.Key.String(), err)
		}
	}
	if !strings.HasPrefix(alice.Key.Fingerprint(), "SHA256:") || strings.HasSuffix(alice.Key.Fingerprint(), "=") {
		t.Fatalf("fingerprint %s", alice.Key.Fingerprint())
	}
}

func TestArmorRoundTrips(t *testing.T) {
	blob := alice.Sign([]byte("x"), persontest.Opts{})
	got, err := person.Unarmor(person.Armor(blob))
	if err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("%v", err)
	}
	if _, err := person.Unarmor("-----BEGIN SSH SIGNATURE-----\n-----END SSH SIGNATURE-----\n"); err == nil {
		t.Fatal("an empty armor reads")
	}
}

// FuzzParseSignature checks that the SSHSIG parser never panics, that what it accepts is exactly its own encoding
// (one blob per signature: nothing ignored, nothing after it), and that Verify agrees with it.
func FuzzParseSignature(f *testing.F) {
	msg := bindingMessage().Bytes()
	f.Add(alice.Sign(msg, persontest.Opts{}))
	f.Add(alice.Sign(msg, persontest.Opts{Hash: "sha256"}))
	f.Add(carolSK.Sign(msg, persontest.Opts{Flags: 5, Counter: 9}))
	f.Add(alice.Sign(msg, persontest.Opts{Reserved: []byte("x")}))
	f.Add(append(alice.Sign(msg, persontest.Opts{}), 0))
	f.Add([]byte("SSHSIG"))
	f.Fuzz(func(t *testing.T, blob []byte) {
		s, err := person.ParseSignature(blob)
		if err != nil {
			if person.Verify(alice.Key, msg, blob) == nil {
				t.Fatal("Verify accepts a blob ParseSignature refuses")
			}
			return
		}
		inner := wire(nil, []byte(s.Key.Type), s.Sig)
		if s.Key.Type == person.TypeSKEd25519 {
			inner = append(inner, s.Flags)
			inner = append(inner, byte(s.Counter>>24), byte(s.Counter>>16), byte(s.Counter>>8), byte(s.Counter))
		}
		again := persontest.Blob(s.Key.Blob(), 1, s.Namespace, nil, s.Hash, inner)
		if !bytes.Equal(again, blob) {
			t.Fatalf("ParseSignature reads %x as a signature whose blob is %x", blob, again)
		}
		if err := person.Verify(s.Key, msg, blob); err == nil {
			if s.Namespace != person.Namespace || (s.Key.Type == person.TypeSKEd25519 && s.Flags&1 == 0) {
				t.Fatalf("Verify accepts %+v", s)
			}
		}
	})
}

// FuzzParseKey checks that a key text the parser accepts is exactly the key's own text.
func FuzzParseKey(f *testing.F) {
	f.Add(alice.Key.String())
	f.Add(carolSK.Key.String())
	f.Add(alice.Key.String() + " comment")
	f.Fuzz(func(t *testing.T, text string) {
		k, err := person.ParseKey(text)
		if err != nil {
			return
		}
		if k.String() != text {
			t.Fatalf("ParseKey reads %q as %q", text, k.String())
		}
		if again, err := person.ParseKeyBlob(k.Blob()); err != nil || !again.Equal(k) {
			t.Fatalf("%q: its blob reads back as %v (%v)", text, again, err)
		}
	})
}
