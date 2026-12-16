// Package person is what a person signs with: the person key, an Ed25519 key in OpenSSH's format, its fingerprint,
// the statements a person signs and the SSHSIG signatures over them (docs/protocol.md, "Person keys"). It checks a
// signature itself, over crypto/ed25519, so what it accepts is fixed by this code and not by a library's next release.
// It reads two key types: ssh-ed25519, a key in a file, and sk-ssh-ed25519@openssh.com, a key on a FIDO security key.
package person

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// The key types a person key may be.
const (
	TypeEd25519   = "ssh-ed25519"
	TypeSKEd25519 = "sk-ssh-ed25519@openssh.com"
)

// MaxKeyText is the longest a key's text may be.
const MaxKeyText = 256

// Key is a person key: an Ed25519 public key, and for a security key the application it was made for.
type Key struct {
	Type string
	Pub  ed25519.PublicKey
	App  string // a security key's application, which starts with "ssh:"
}

// Blob is the key in SSH's wire format, as an SSHSIG signature and authorized_keys carry it.
func (k Key) Blob() []byte {
	var b []byte
	b = putString(b, []byte(k.Type))
	b = putString(b, k.Pub)
	if k.Type == TypeSKEd25519 {
		b = putString(b, []byte(k.App))
	}
	return b
}

// String is the key as authorized_keys writes it, with no comment: the type, a space and the blob in base64.
func (k Key) String() string { return k.Type + " " + base64.StdEncoding.EncodeToString(k.Blob()) }

// Fingerprint is the key's fingerprint as ssh-keygen -l prints it: SHA256: and the unpadded base64 of the blob's hash.
func (k Key) Fingerprint() string {
	h := sha256.Sum256(k.Blob())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
}

// Equal reports whether k and o are the same key.
func (k Key) Equal(o Key) bool {
	return k.Type == o.Type && bytes.Equal(k.Pub, o.Pub) && k.App == o.App
}

// ParseKey reads a key's text: the type, one space and the standard base64 of its blob, with nothing else, at most
// MaxKeyText bytes. The type must be the blob's, and the base64 the only encoding of those bytes.
func ParseKey(text string) (Key, error) {
	if len(text) > MaxKeyText {
		return Key{}, fmt.Errorf("a person key is at most %d bytes", MaxKeyText)
	}
	typ, b64, ok := strings.Cut(text, " ")
	if !ok || typ == "" || b64 == "" {
		return Key{}, errors.New("a person key is its type, a space and its blob in base64, with no comment")
	}
	blob, err := base64.StdEncoding.Strict().DecodeString(b64)
	if err != nil || base64.StdEncoding.EncodeToString(blob) != b64 {
		return Key{}, errors.New("a person key's blob isn't in standard base64")
	}
	k, err := ParseKeyBlob(blob)
	if err != nil {
		return Key{}, err
	}
	if k.Type != typ {
		return Key{}, fmt.Errorf("the key's text names %q and its blob %q", typ, k.Type)
	}
	return k, nil
}

// ParseKeyBlob reads a key in SSH's wire format, with nothing after it: an ssh-ed25519 key, or an
// sk-ssh-ed25519@openssh.com key whose application starts with "ssh:".
func ParseKeyBlob(blob []byte) (Key, error) {
	r := reader{b: blob}
	typ := string(r.str())
	pub := r.str()
	var k Key
	switch typ {
	case TypeEd25519:
		k = Key{Type: typ, Pub: pub}
	case TypeSKEd25519:
		k = Key{Type: typ, Pub: pub, App: string(r.str())}
	default:
		if r.err != nil {
			return Key{}, errors.New("a person key's blob doesn't parse")
		}
		return Key{}, fmt.Errorf("a person key is %s or %s, not %q", TypeEd25519, TypeSKEd25519, typ)
	}
	if err := r.done(); err != nil {
		return Key{}, fmt.Errorf("a person key's blob doesn't parse: %w", err)
	}
	if len(pub) != ed25519.PublicKeySize {
		return Key{}, fmt.Errorf("an Ed25519 key is %d bytes, not %d", ed25519.PublicKeySize, len(pub))
	}
	if typ == TypeSKEd25519 && !strings.HasPrefix(k.App, "ssh:") {
		return Key{}, fmt.Errorf("a security key's application starts with ssh:, not %q", k.App)
	}
	if strings.IndexByte(k.App, 0) >= 0 {
		return Key{}, errors.New("a security key's application holds a NUL byte")
	}
	if err := checkPoint(pub); err != nil {
		return Key{}, err
	}
	k.Pub = bytes.Clone(pub)
	return k, nil
}

// Ed25519's field prime p = 2^255-19, its curve's d = -121665/121666 and a square root of -1, mod p.
var (
	fieldP = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	curveD = new(big.Int).Mod(new(big.Int).Mul(big.NewInt(-121665),
		new(big.Int).ModInverse(big.NewInt(121666), fieldP)), fieldP)
	sqrtM1 = new(big.Int).Exp(big.NewInt(2), new(big.Int).Rsh(new(big.Int).Sub(fieldP, big.NewInt(1)), 2), fieldP)
)

// checkPoint refuses a public key that isn't the one encoding of a point on Ed25519 (RFC 8032, 5.1.3), or whose point
// has small order, [8]A the identity: under such a key a signature whose R is a small-order point and S zero verifies
// for messages anyone can find, in Go's crypto/ed25519 as in most libraries, and Go reads the encodings RFC 8032
// refuses where other checkers don't.
func checkPoint(pub []byte) error {
	sign := uint(pub[31] >> 7)
	le := bytes.Clone(pub)
	le[31] &= 0x7f
	y := new(big.Int).SetBytes(reverse(le))
	if y.Cmp(fieldP) >= 0 {
		return errors.New("a person key isn't the one encoding of its point: its y is 2^255-19 or more")
	}
	x, ok := recoverX(y)
	if !ok {
		return errors.New("a person key isn't a point on Ed25519")
	}
	if x.Sign() == 0 && sign == 1 {
		return errors.New("a person key isn't the one encoding of its point: its x is 0 and its sign bit is set")
	}
	if x.Bit(0) != sign {
		x.Sub(fieldP, x)
	}
	for range 3 {
		x, y = double(x, y)
	}
	if x.Sign() == 0 && y.Cmp(big.NewInt(1)) == 0 {
		return errors.New("a person key is one of Ed25519's 8 points of small order, under which anyone can sign")
	}
	return nil
}

// recoverX is the x, even or 0, of the point with y on -x^2 + y^2 = 1 + d x^2 y^2, and whether there is one.
func recoverX(y *big.Int) (*big.Int, bool) {
	p := fieldP
	yy := new(big.Int).Mul(y, y)
	u := new(big.Int).Mod(new(big.Int).Sub(yy, big.NewInt(1)), p)
	v := new(big.Int).Mod(new(big.Int).Add(new(big.Int).Mul(curveD, yy), big.NewInt(1)), p)
	xx := new(big.Int).Mod(new(big.Int).Mul(u, new(big.Int).ModInverse(v, p)), p)
	x := new(big.Int).Exp(xx, new(big.Int).Rsh(new(big.Int).Add(p, big.NewInt(3)), 3), p)
	sq := func(a *big.Int) *big.Int { return new(big.Int).Mod(new(big.Int).Mul(a, a), p) }
	if sq(x).Cmp(xx) != 0 {
		x.Mod(x.Mul(x, sqrtM1), p)
		if sq(x).Cmp(xx) != 0 {
			return nil, false
		}
	}
	if x.Bit(0) == 1 {
		x.Sub(p, x)
	}
	return x, true
}

// double is 2(x, y) on Ed25519 in affine coordinates; the formula is complete, as d isn't a square mod p.
func double(x, y *big.Int) (*big.Int, *big.Int) {
	p := fieldP
	xy := new(big.Int).Mod(new(big.Int).Mul(x, y), p)
	dxxyy := new(big.Int).Mod(new(big.Int).Mul(curveD, new(big.Int).Mul(xy, xy)), p)
	x3 := new(big.Int).Mul(new(big.Int).Lsh(xy, 1), new(big.Int).ModInverse(new(big.Int).Add(dxxyy, big.NewInt(1)), p))
	num := new(big.Int).Add(new(big.Int).Mul(x, x), new(big.Int).Mul(y, y))
	den := new(big.Int).Mod(new(big.Int).Sub(big.NewInt(1), dxxyy), p)
	y3 := new(big.Int).Mul(num, new(big.Int).ModInverse(den, p))
	return x3.Mod(x3, p), y3.Mod(y3, p)
}

func reverse(b []byte) []byte {
	out := make([]byte, len(b))
	for i := range b {
		out[len(b)-1-i] = b[i]
	}
	return out
}

// reader reads SSH's wire format: uint32 lengths and the bytes they count, big-endian. The first error sticks.
type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n > len(r.b) {
		r.err = errors.New("it ends early")
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) u32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}

func (r *reader) byte1() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *reader) str() []byte {
	n := r.u32()
	if r.err == nil && uint64(n) > uint64(len(r.b)) {
		r.err = errors.New("a string runs past its end")
		return nil
	}
	return r.take(int(n))
}

// done is the reader's error, or one for bytes left after what it read.
func (r *reader) done() error {
	if r.err == nil && len(r.b) > 0 {
		return fmt.Errorf("%d bytes after its end", len(r.b))
	}
	return r.err
}

func putString(b, s []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(s)))
	return append(b, s...)
}
