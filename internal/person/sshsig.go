package person

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Namespace is the SSHSIG namespace every person signature is made in, which keeps it apart from git's commit
// signatures, ssh-keygen's file signatures and any other use of the same key.
const Namespace = "oas-person"

// MaxSig is the most bytes a signature's base64 may take in an entry.
const MaxSig = 1024

// FlagUserPresence is the bit of a security key's flags that says the person touched it; FlagUserVerification, that
// it checked their PIN or biometric too.
const (
	FlagUserPresence     = 0x01
	FlagUserVerification = 0x04
)

const (
	sigMagic   = "SSHSIG"
	sigVersion = 1
)

// Signature is an SSHSIG signature, parsed (OpenSSH's PROTOCOL.sshsig).
type Signature struct {
	Key       Key
	Namespace string
	Hash      string // sha512 or sha256
	Sig       []byte // the Ed25519 signature, 64 bytes
	Flags     byte   // a security key's flags
	Counter   uint32 // a security key's counter
}

// ParseSignature reads an SSHSIG blob exactly: the magic, version 1, a person key, the namespace, an empty reserved
// field, a hash of sha512 or sha256, and the signature, of the key's type and nothing more, with nothing after it.
func ParseSignature(blob []byte) (*Signature, error) {
	r := reader{b: blob}
	if string(r.take(len(sigMagic))) != sigMagic {
		return nil, errors.New("an SSHSIG signature starts with SSHSIG")
	}
	if v := r.u32(); r.err == nil && v != sigVersion {
		return nil, fmt.Errorf("an SSHSIG signature is version %d, not %d", sigVersion, v)
	}
	keyBlob := r.str()
	ns := r.str()
	reserved := r.str()
	hash := r.str()
	inner := r.str()
	if err := r.done(); err != nil {
		return nil, fmt.Errorf("the SSHSIG signature doesn't parse: %w", err)
	}
	k, err := ParseKeyBlob(keyBlob)
	if err != nil {
		return nil, err
	}
	if len(reserved) != 0 {
		return nil, errors.New("an SSHSIG signature's reserved field is empty")
	}
	s := &Signature{Key: k, Namespace: string(ns), Hash: string(hash)}
	if s.Hash != "sha512" && s.Hash != "sha256" {
		return nil, fmt.Errorf("an SSHSIG signature's hash is sha512 or sha256, not %q", s.Hash)
	}
	r = reader{b: inner}
	if typ := string(r.str()); r.err == nil && typ != k.Type {
		return nil, fmt.Errorf("a %s key's signature is of type %q", k.Type, typ)
	}
	s.Sig = r.str()
	if k.Type == TypeSKEd25519 {
		s.Flags = r.byte1()
		s.Counter = r.u32()
	}
	if err := r.done(); err != nil {
		return nil, fmt.Errorf("the signature inside the SSHSIG doesn't parse: %w", err)
	}
	if len(s.Sig) != ed25519.SignatureSize {
		return nil, fmt.Errorf("an Ed25519 signature is %d bytes, not %d", ed25519.SignatureSize, len(s.Sig))
	}
	s.Sig = bytes.Clone(s.Sig)
	return s, nil
}

// SignedData is what an SSHSIG signature's key signs for message in namespace ns: the magic, the namespace, an empty
// reserved field, the hash's name and the message's hash.
func SignedData(ns, hash string, message []byte) ([]byte, error) {
	var h []byte
	switch hash {
	case "sha512":
		s := sha512.Sum512(message)
		h = s[:]
	case "sha256":
		s := sha256.Sum256(message)
		h = s[:]
	default:
		return nil, fmt.Errorf("no hash %q", hash)
	}
	b := []byte(sigMagic)
	b = putString(b, []byte(ns))
	b = putString(b, nil)
	b = putString(b, []byte(hash))
	return putString(b, h), nil
}

// SKPayload is what a security key signs for data: the hash of its application, its flags, its counter and the hash
// of the data (OpenSSH's PROTOCOL.u2f).
func SKPayload(app string, flags byte, counter uint32, data []byte) []byte {
	ah, dh := sha256.Sum256([]byte(app)), sha256.Sum256(data)
	b := append(ah[:], flags)
	b = binary.BigEndian.AppendUint32(b, counter)
	return append(b, dh[:]...)
}

// Verify checks that blob is key's SSHSIG signature of message in the namespace oas-person: it parses exactly, names
// key, and verifies; a security key's signature also carries the user presence flag.
func Verify(key Key, message, blob []byte) error {
	s, err := ParseSignature(blob)
	if err != nil {
		return err
	}
	if !s.Key.Equal(key) {
		return fmt.Errorf("the signature is by %s, not %s", s.Key.Fingerprint(), key.Fingerprint())
	}
	if s.Namespace != Namespace {
		return fmt.Errorf("the signature is in the namespace %q, not %s", s.Namespace, Namespace)
	}
	data, err := SignedData(s.Namespace, s.Hash, message)
	if err != nil {
		return err
	}
	if key.Type == TypeSKEd25519 {
		if s.Flags&FlagUserPresence == 0 {
			return errors.New("the security key's signature doesn't say the person touched it")
		}
		data = SKPayload(key.App, s.Flags, s.Counter, data)
	}
	if !ed25519.Verify(key.Pub, data, s.Sig) {
		return errors.New("the signature doesn't verify")
	}
	return nil
}

// VerifyBase64 is Verify for a signature as an entry carries it: the blob in standard base64, at most MaxSig bytes.
func VerifyBase64(key Key, message []byte, sig string) error {
	blob, err := DecodeSig(sig)
	if err != nil {
		return err
	}
	return Verify(key, message, blob)
}

// DecodeSig reads a signature as an entry carries it: an SSHSIG blob in standard base64, at most MaxSig bytes.
func DecodeSig(sig string) ([]byte, error) {
	if len(sig) > MaxSig {
		return nil, fmt.Errorf("a person signature is at most %d bytes of base64", MaxSig)
	}
	blob, err := base64.StdEncoding.Strict().DecodeString(sig)
	if err != nil || base64.StdEncoding.EncodeToString(blob) != sig {
		return nil, errors.New("a person signature is an SSHSIG blob in standard base64")
	}
	return blob, nil
}

const (
	armorBegin = "-----BEGIN SSH SIGNATURE-----"
	armorEnd   = "-----END SSH SIGNATURE-----"
)

// Armor is blob as ssh-keygen -Y sign writes it.
func Armor(blob []byte) string {
	b64 := base64.StdEncoding.EncodeToString(blob)
	var sb strings.Builder
	sb.WriteString(armorBegin + "\n")
	for len(b64) > 70 {
		sb.WriteString(b64[:70] + "\n")
		b64 = b64[70:]
	}
	sb.WriteString(b64 + "\n" + armorEnd + "\n")
	return sb.String()
}

// Unarmor reads a signature as ssh-keygen -Y sign writes it, back to its blob.
func Unarmor(text string) ([]byte, error) {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
	if len(lines) < 3 || lines[0] != armorBegin || lines[len(lines)-1] != armorEnd {
		return nil, errors.New("not an armored SSH signature")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.Join(lines[1:len(lines)-1], ""))
	if err != nil {
		return nil, errors.New("an armored SSH signature's body isn't base64")
	}
	return blob, nil
}
