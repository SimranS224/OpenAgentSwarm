package tlog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/mod/sumdb/note"
)

// Signature type bytes from c2sp.org/signed-note: a plain Ed25519 note signature, which a log signs its checkpoints
// with, and a timestamped Ed25519 checkpoint cosignature (c2sp.org/tlog-cosignature, cosignature/v1), which witnesses
// sign with.
const (
	TypeEd25519     = 0x01
	TypeCosignature = 0x04
)

// Cosigner signs c2sp.org/tlog-cosignature cosignature/v1 checkpoint cosignatures with an Ed25519 key. It is a
// note.Signer, so note.Sign adds its line to a checkpoint.
type Cosigner struct {
	name string
	priv ed25519.PrivateKey
	hash uint32
	// VKey is the verifier key: <name>+<key ID>+base64(0x04 ‖ public key).
	VKey string
	// Now is the clock the timestamps come from; nil means time.Now.
	Now func() time.Time
}

// NewCosigner wraps an Ed25519 key as a cosignature/v1 cosigner named name.
func NewCosigner(name string, priv ed25519.PrivateKey) (*Cosigner, error) {
	if !validKeyName(name) {
		return nil, fmt.Errorf("bad cosigner name %q", name)
	}
	pub := priv.Public().(ed25519.PublicKey)
	c := &Cosigner{name: name, priv: priv, hash: keyID(name, TypeCosignature, pub)}
	c.VKey = vkeyFor(name, TypeCosignature, pub)
	return c, nil
}

// Name is the cosigner's name, the key name on its signature lines.
func (c *Cosigner) Name() string { return c.name }

// KeyHash is the key ID: SHA-256(name ‖ 0x0A ‖ 0x04 ‖ public key)[:4].
func (c *Cosigner) KeyHash() uint32 { return c.hash }

// Sign cosigns a checkpoint's note text: the result is the 8-byte big-endian timestamp followed by the Ed25519
// signature of the cosignature/v1 message. It refuses text that isn't a checkpoint.
func (c *Cosigner) Sign(text []byte) ([]byte, error) {
	if _, err := ParseCheckpointText(string(text)); err != nil {
		return nil, fmt.Errorf("not a checkpoint: %w", err)
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	ts := uint64(now().Unix())
	sig := binary.BigEndian.AppendUint64(make([]byte, 0, 8+ed25519.SignatureSize), ts)
	return append(sig, ed25519.Sign(c.priv, CosignedMessage(ts, text))...), nil
}

// Lines cosigns a checkpoint's note text and returns the signature line, as a witness answers add-checkpoint.
func (c *Cosigner) Lines(text string) ([]byte, error) {
	sig, err := c.Sign([]byte(text))
	if err != nil {
		return nil, err
	}
	return []byte(signatureLine(c.name, c.hash, sig)), nil
}

// Cosign appends this cosigner's line to a signed checkpoint, keeping the signatures it has.
func (c *Cosigner) Cosign(signed []byte) ([]byte, error) {
	i := bytes.LastIndex(signed, []byte("\n\n"))
	if i < 0 {
		return nil, errors.New("not a signed note")
	}
	line, err := c.Lines(string(signed[:i+1]))
	if err != nil {
		return nil, err
	}
	return append(append([]byte(nil), signed...), line...), nil
}

func signatureLine(name string, hash uint32, sig []byte) string {
	raw := append(binary.BigEndian.AppendUint32(nil, hash), sig...)
	return "— " + name + " " + base64.StdEncoding.EncodeToString(raw) + "\n"
}

// CosignedMessage is what a cosignature/v1 signature signs: "cosignature/v1", the timestamp line, then the checkpoint's
// note text (origin, size, root hash and any extension lines), each line ending in a newline.
func CosignedMessage(timestamp uint64, text []byte) []byte {
	return append([]byte("cosignature/v1\ntime "+strconv.FormatUint(timestamp, 10)+"\n"), text...)
}

type cosignatureVerifier struct {
	name string
	hash uint32
	pub  ed25519.PublicKey
}

func (v *cosignatureVerifier) Name() string    { return v.name }
func (v *cosignatureVerifier) KeyHash() uint32 { return v.hash }

// Verify checks a cosignature/v1 signature over a checkpoint's note text. It doesn't look at the timestamp beyond
// what it signs, so the answer never depends on the clock and replicas agree on it.
func (v *cosignatureVerifier) Verify(text, sig []byte) bool {
	if len(sig) != 8+ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(v.pub, CosignedMessage(binary.BigEndian.Uint64(sig[:8]), text), sig[8:])
}

// NewVerifier parses a verifier key of either type OAS uses: a plain Ed25519 note key (type 0x01) or an Ed25519
// cosignature/v1 key (type 0x04). Any other type is refused.
func NewVerifier(vkey string) (note.Verifier, error) {
	if v, err := note.NewVerifier(vkey); err == nil {
		return v, nil // a plain Ed25519 key, parsed exactly as before cosignatures
	}
	name, hash, typ, pub, err := parseVKey(vkey)
	if err != nil {
		return nil, err
	}
	if typ != TypeCosignature {
		return nil, fmt.Errorf("unsupported verifier key type 0x%02x", typ)
	}
	if keyID(name, TypeCosignature, pub) != hash {
		return nil, errors.New("verifier key ID doesn't match the key")
	}
	return &cosignatureVerifier{name: name, hash: hash, pub: pub}, nil
}

// CosignatureVKey is the cosignature/v1 verifier key for the Ed25519 key a verifier key of either type names, under
// the same name.
func CosignatureVKey(vkey string) (string, error) {
	name, _, typ, pub, err := parseVKey(vkey)
	if err != nil {
		return "", err
	}
	if typ != TypeEd25519 && typ != TypeCosignature {
		return "", fmt.Errorf("unsupported verifier key type 0x%02x", typ)
	}
	return vkeyFor(name, TypeCosignature, pub), nil
}

// witnessVerifiers are the verifiers that count as a witness's signature. A cosignature/v1 key verifies its own
// cosignatures. A plain Ed25519 key is what OAS witnesses signed with before they spoke c2sp.org/tlog-witness: it
// verifies those plain signatures, and also that key's cosignature/v1 signatures under the same name, so a swarm or a
// member that pinned an OAS witness's old key keeps counting it after the witness upgrades.
func witnessVerifiers(vkey string) ([]note.Verifier, error) {
	v, err := NewVerifier(vkey)
	if err != nil {
		return nil, err
	}
	if _, ok := v.(*cosignatureVerifier); ok {
		return []note.Verifier{v}, nil
	}
	cos, err := CosignatureVKey(vkey)
	if err != nil {
		return []note.Verifier{v}, nil
	}
	alias, err := NewVerifier(cos)
	if err != nil {
		return []note.Verifier{v}, nil
	}
	return []note.Verifier{v, alias}, nil
}

func parseVKey(vkey string) (name string, hash uint32, typ byte, pub ed25519.PublicKey, err error) {
	name, rest, _ := strings.Cut(vkey, "+")
	id, key, ok := strings.Cut(rest, "+")
	if !ok || !validKeyName(name) || len(id) != 8 {
		return "", 0, 0, nil, errors.New("malformed verifier key")
	}
	h, err := strconv.ParseUint(id, 16, 32)
	if err != nil {
		return "", 0, 0, nil, errors.New("malformed verifier key ID")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(key)
	if err != nil || len(raw) == 0 || base64.StdEncoding.EncodeToString(raw) != key {
		return "", 0, 0, nil, errors.New("malformed verifier key material")
	}
	if (raw[0] == TypeEd25519 || raw[0] == TypeCosignature) && len(raw) != 1+ed25519.PublicKeySize {
		return "", 0, 0, nil, errors.New("an Ed25519 verifier key holds a 32-byte key")
	}
	return name, uint32(h), raw[0], ed25519.PublicKey(raw[1:]), nil
}

func keyID(name string, typ byte, pub []byte) uint32 {
	h := sha256.New()
	h.Write([]byte(name + "\n"))
	h.Write([]byte{typ})
	h.Write(pub)
	return binary.BigEndian.Uint32(h.Sum(nil))
}

func vkeyFor(name string, typ byte, pub []byte) string {
	return fmt.Sprintf("%s+%08x+%s", name, keyID(name, typ, pub),
		base64.StdEncoding.EncodeToString(append([]byte{typ}, pub...)))
}

// validKeyName follows c2sp.org/signed-note: non-empty, no Unicode spaces, no plus signs.
func validKeyName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == '+' })
}
