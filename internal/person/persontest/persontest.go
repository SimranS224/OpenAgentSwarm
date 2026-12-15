// Package persontest makes person keys and their SSHSIG signatures in Go, for tests and conformance vectors only;
// nothing outside tests imports it. A software key signs as ssh-keygen -Y sign does, byte for byte, since Ed25519 is
// deterministic. A security key's signature is built from OpenSSH's PROTOCOL.u2f and PROTOCOL.sshsig, with a plain
// Ed25519 key signing the payload an authenticator would: no test here can touch a security key, and stock ssh-keygen
// signs with an sk key only through a FIDO authenticator.
package persontest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
)

// Signer is a person key and its private half: a test-only key, never one a person uses.
type Signer struct {
	Key  person.Key
	Priv ed25519.PrivateKey
}

// Seed is a 32-byte seed derived from name, so a vector's keys are the same on every run.
func Seed(name string) []byte {
	s := sha256.Sum256([]byte("oas person test key\n" + name))
	return s[:]
}

// Ed25519 is an ssh-ed25519 person key from seed.
func Ed25519(seed []byte) Signer {
	priv := ed25519.NewKeyFromSeed(seed)
	return Signer{Key: person.Key{Type: person.TypeEd25519, Pub: priv.Public().(ed25519.PublicKey)}, Priv: priv}
}

// SK is an sk-ssh-ed25519@openssh.com person key from seed, for application app: the Ed25519 key an authenticator
// would hold.
func SK(seed []byte, app string) Signer {
	priv := ed25519.NewKeyFromSeed(seed)
	return Signer{Key: person.Key{Type: person.TypeSKEd25519, Pub: priv.Public().(ed25519.PublicKey), App: app},
		Priv: priv}
}

// Opts are what a signature may be made with, for vectors that bend one of them.
type Opts struct {
	Namespace string // default oas-person
	Hash      string // default sha512
	Flags     byte   // a security key's flags; user presence when zero, unless RawFlags
	RawFlags  bool   // take Flags as given, zero included
	Counter   uint32
	Reserved  []byte // put in the blob's reserved field, which the signature never covers
	Version   uint32 // default 1
	SigType   string // the inner signature's type; default the key's
}

// Sign is s's SSHSIG blob of msg, under o.
func (s Signer) Sign(msg []byte, o Opts) []byte {
	if o.Namespace == "" {
		o.Namespace = person.Namespace
	}
	if o.Hash == "" {
		o.Hash = "sha512"
	}
	if o.Version == 0 {
		o.Version = 1
	}
	if o.SigType == "" {
		o.SigType = s.Key.Type
	}
	data, err := person.SignedData(o.Namespace, o.Hash, msg)
	if err != nil { // a hash person refuses: the SHA-512 under its name, as a signer that took the name would sign
		h := sha512.Sum512(msg)
		data = str(str(str(str([]byte("SSHSIG"), []byte(o.Namespace)), nil), []byte(o.Hash)), h[:])
	}
	var inner []byte
	inner = str(inner, []byte(o.SigType))
	if s.Key.Type == person.TypeSKEd25519 {
		if o.Flags == 0 && !o.RawFlags {
			o.Flags = person.FlagUserPresence
		}
		inner = str(inner, ed25519.Sign(s.Priv, person.SKPayload(s.Key.App, o.Flags, o.Counter, data)))
		inner = append(inner, o.Flags)
		inner = binary.BigEndian.AppendUint32(inner, o.Counter)
	} else {
		inner = str(inner, ed25519.Sign(s.Priv, data))
	}
	return Blob(s.Key.Blob(), o.Version, o.Namespace, o.Reserved, o.Hash, inner)
}

// Blob is an SSHSIG blob of its parts as given.
func Blob(key []byte, version uint32, ns string, reserved []byte, hash string, inner []byte) []byte {
	b := []byte("SSHSIG")
	b = binary.BigEndian.AppendUint32(b, version)
	b = str(b, key)
	b = str(b, []byte(ns))
	b = str(b, reserved)
	b = str(b, []byte(hash))
	return str(b, inner)
}

// SmallOrder are Ed25519's 8 points of small order, [8]A the identity, in their one encoding each, then the 6
// encodings of them RFC 8032 refuses, which Go's crypto/ed25519 reads.
var SmallOrder = []struct {
	Name      string
	Pub       []byte
	Canonical bool
}{
	{"the identity", unhex("0100000000000000000000000000000000000000000000000000000000000000"), true},
	{"the point of order 2", unhex("ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"), true},
	{"a point of order 4", unhex("0000000000000000000000000000000000000000000000000000000000000000"), true},
	{"the other point of order 4", unhex("0000000000000000000000000000000000000000000000000000000000000080"), true},
	{"a point of order 8", unhex("c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a"), true},
	{"its negation", unhex("c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa"), true},
	{"another point of order 8", unhex("26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05"), true},
	{"its negation", unhex("26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85"), true},
	{"the identity, its sign bit set", unhex("0100000000000000000000000000000000000000000000000000000000000080"), false},
	{"the point of order 2, its sign bit set", unhex("ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"), false},
	{"the identity as y = p+1", unhex("eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"), false},
	{"the identity as y = p+1, its sign bit set", unhex("eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"), false},
	{"a point of order 4 as y = p", unhex("edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"), false},
	{"the other point of order 4 as y = p", unhex("edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"), false},
}

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// Forged is an SSHSIG blob under k whose Ed25519 signature has R the identity and S zero, a security key's with user
// presence: [S]B - [h]A is the identity for every h when A is, so crypto/ed25519 takes it for any message under the
// identity, and under another small-order key for the messages whose h is a multiple of A's order.
func Forged(k person.Key) []byte {
	sig := make([]byte, 64)
	sig[0] = 1
	inner := str(str(nil, []byte(k.Type)), sig)
	if k.Type == person.TypeSKEd25519 {
		inner = append(inner, person.FlagUserPresence)
		inner = binary.BigEndian.AppendUint32(inner, 1)
	}
	return Blob(k.Blob(), 1, person.Namespace, nil, "sha512", inner)
}

// SignStatement is s's signature of st, as an entry carries it.
func (s Signer) SignStatement(st person.Statement) string {
	return base64.StdEncoding.EncodeToString(s.Sign(st.Bytes(), Opts{}))
}

// BindingSig is s's signature of st as a binding's sigs hold it.
func (s Signer) BindingSig(st person.Statement) person.Sig {
	return person.Sig{Key: s.Key.Fingerprint(), Sig: s.SignStatement(st)}
}

// OpenSSHPrivateKey is an ssh-ed25519 signer's private key in OpenSSH's unencrypted format, for ssh-keygen -Y sign in
// a test's temporary folder.
func (s Signer) OpenSSHPrivateKey() []byte {
	if s.Key.Type != person.TypeEd25519 {
		panic("only a software key has a private key file")
	}
	var priv []byte
	check := binary.BigEndian.Uint32(s.Key.Pub[:4])
	priv = binary.BigEndian.AppendUint32(priv, check)
	priv = binary.BigEndian.AppendUint32(priv, check)
	priv = str(priv, []byte(s.Key.Type))
	priv = str(priv, s.Key.Pub)
	priv = str(priv, s.Priv)
	priv = str(priv, nil) // no comment
	for i := byte(1); len(priv)%8 != 0; i++ {
		priv = append(priv, i)
	}
	b := []byte("openssh-key-v1\x00")
	b = str(b, []byte("none"))
	b = str(b, []byte("none"))
	b = str(b, nil)
	b = binary.BigEndian.AppendUint32(b, 1)
	b = str(b, s.Key.Blob())
	b = str(b, priv)
	return pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: b})
}

func str(b, s []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(s)))
	return append(b, s...)
}
