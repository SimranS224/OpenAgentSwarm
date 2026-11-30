package tlog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	sumtlog "golang.org/x/mod/sumdb/tlog"
)

// The checkpoint text of the c2sp.org/tlog-checkpoint and tlog-cosignature examples.
const specCheckpoint = "example.com/behind-the-sofa\n20852163\nCsUYapGGPo4dkMgIAUqom/Xajj7h2fB2MPA3j2jxq2I=\n"

func fixedCosigner(t *testing.T, name string, seed byte, at int64) *Cosigner {
	t.Helper()
	c, err := NewCosigner(name, ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	c.Now = func() time.Time { return time.Unix(at, 0) }
	return c
}

// TestCosignatureV1Format checks the bytes c2sp.org/tlog-cosignature fixes for an Ed25519 checkpoint cosignature:
// the signed message, the 8-byte timestamp before the signature, the key ID and the verifier key.
func TestCosignatureV1Format(t *testing.T) {
	msg := CosignedMessage(1679315147, []byte(specCheckpoint))
	want := "cosignature/v1\ntime 1679315147\nexample.com/behind-the-sofa\n20852163\n" +
		"CsUYapGGPo4dkMgIAUqom/Xajj7h2fB2MPA3j2jxq2I=\n"
	if string(msg) != want {
		t.Fatalf("signed message:\n%q\nwant\n%q", msg, want)
	}
	c := fixedCosigner(t, "witness.example/w1", 7, 1679315147)
	pub := c.priv.Public().(ed25519.PublicKey)
	sum := sha256.Sum256(append([]byte("witness.example/w1\n\x04"), pub...))
	if c.KeyHash() != binary.BigEndian.Uint32(sum[:4]) {
		t.Fatalf("key ID %08x, want SHA-256(name ‖ 0x0A ‖ 0x04 ‖ key)[:4] = %x", c.KeyHash(), sum[:4])
	}
	wantVKey := fmt.Sprintf("witness.example/w1+%x+%s", sum[:4], base64.StdEncoding.EncodeToString(append([]byte{4}, pub...)))
	if c.VKey != wantVKey {
		t.Fatalf("vkey %s, want %s", c.VKey, wantVKey)
	}
	sig, err := c.Sign([]byte(specCheckpoint))
	if err != nil {
		t.Fatal(err)
	}
	if len(sig) != 72 || binary.BigEndian.Uint64(sig[:8]) != 1679315147 || !ed25519.Verify(pub, msg, sig[8:]) {
		t.Fatalf("the signature isn't timestamp ‖ Ed25519(message): %x", sig)
	}
	line, _ := c.Lines(specCheckpoint)
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(string(line), "— witness.example/w1 "), "\n"))
	if !strings.HasPrefix(string(line), "— witness.example/w1 ") || !bytes.Equal(raw, append(sum[:4:4], sig...)) {
		t.Fatalf("signature line %q", line)
	}
	if _, err := c.Sign([]byte("not\na checkpoint\n")); err == nil {
		t.Fatal("a cosigner signed text that isn't a checkpoint")
	}
}

// TestCosignatureFromAnotherImplementation verifies a cosignature filippo.io/torchwood v0.10.0 (the library behind
// litewitness) made over the spec's example checkpoint, with the Ed25519 key whose seed is 32 bytes of 0x2a.
func TestCosignatureFromAnotherImplementation(t *testing.T) {
	signed := []byte(specCheckpoint + "\n" + torchwoodLine)
	if n := Cosigners(signed, []string{torchwoodVKey}); n != 1 {
		t.Fatalf("torchwood's cosignature didn't verify: %d", n)
	}
	ours := fixedCosigner(t, "witness.example/torchwood", 0x2a, 0)
	if ours.VKey != torchwoodVKey {
		t.Fatalf("the same key and name give another vkey:\n%s\n%s", ours.VKey, torchwoodVKey)
	}
	tampered := []byte(strings.Replace(string(signed), "20852163", "20852164", 1))
	if n := Cosigners(tampered, []string{torchwoodVKey}); n != 0 {
		t.Fatal("a cosignature verified over another checkpoint")
	}
}

// TestWitnessKeyTypes counts cosignatures by key and type: a cosignature/v1 key counts only its cosignatures, and a
// plain key (an OAS witness from before the standard API) counts its plain signatures and, under the same name, its
// key's cosignatures.
func TestWitnessKeyTypes(t *testing.T) {
	host := signer(t, "host")
	cp, err := host.Checkpoint("host/s/x/0", 3, sumtlog.Hash{1})
	if err != nil {
		t.Fatal(err)
	}
	seed := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, 32))
	legacy, _ := NewSigner("w1", seed)
	modern, _ := NewCosigner("w1", seed)
	plainSigned, _ := legacy.Cosign(cp)
	cosigned, _ := modern.Cosign(cp)
	for _, c := range []struct {
		name string
		note []byte
		vkey string
		want int
	}{
		{"cosignature by its cosignature key", cosigned, modern.VKey, 1},
		{"plain signature by its plain key", plainSigned, legacy.VKey, 1},
		{"cosignature by the same key's plain vkey", cosigned, legacy.VKey, 1},
		{"plain signature by a cosignature key", plainSigned, modern.VKey, 0},
		{"the host's own signature", cp, modern.VKey, 0},
	} {
		if n := Cosigners(c.note, []string{c.vkey}); n != c.want {
			t.Errorf("%s: counted %d, want %d", c.name, n, c.want)
		}
	}
	if cp, err := ParseCheckpoint(cosigned, host.VKey, legacy.VKey); err != nil || len(cp.Signers) != 2 {
		t.Fatalf("a checkpoint cosigned by a witness pinned by its old key: %v %+v", err, cp)
	}
	other, _ := NewCosigner("w1", ed25519.NewKeyFromSeed(bytes.Repeat([]byte{10}, 32)))
	forged, _ := other.Cosign(cp)
	if n := Cosigners(forged, []string{modern.VKey, legacy.VKey}); n != 0 {
		t.Fatalf("a cosignature under w1's name by another key counted %d times", n)
	}
	parts := strings.SplitN(modern.VKey, "+", 3)
	if _, err := NewVerifier(parts[0] + "+00000000+" + parts[2]); err == nil {
		t.Fatal("a vkey whose key ID doesn't match was accepted")
	}
}

func TestMergeCosignaturesKeepsOneLinePerKey(t *testing.T) {
	host := signer(t, "host")
	cp, _ := host.Checkpoint("host/s/x/0", 3, sumtlog.Hash{1})
	early := fixedCosigner(t, "w", 3, 100)
	late := fixedCosigner(t, "w", 3, 200)
	a, _ := early.Cosign(cp)
	b, _ := late.Cosign(cp)
	merged := MergeCosignatures(cp, a, b)
	if !bytes.Equal(merged, a) {
		t.Fatalf("two cosignatures from one key were merged:\n%s", merged)
	}
}

func TestAddCosignatures(t *testing.T) {
	host := signer(t, "host")
	cp, _ := host.Checkpoint("host/s/x/0", 3, sumtlog.Hash{1})
	w := fixedCosigner(t, "w", 3, 100)
	stranger := fixedCosigner(t, "x", 4, 100)
	mine, _ := w.Lines(strings.SplitN(string(cp), "\n\n", 2)[0] + "\n")
	theirs, _ := stranger.Lines(strings.SplitN(string(cp), "\n\n", 2)[0] + "\n")
	out, err := AddCosignatures(cp, append(append([]byte(nil), theirs...), mine...), w.VKey)
	if err != nil || !bytes.Equal(out, append(append([]byte(nil), cp...), mine...)) {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := AddCosignatures(cp, theirs, w.VKey); err == nil {
		t.Fatal("an answer with no cosignature from the witness's key was taken")
	}
	if _, err := AddCosignatures(cp, []byte("ok\n"), w.VKey); err == nil {
		t.Fatal("an answer that isn't signature lines was taken")
	}
}

func TestAddCheckpointRequestFormat(t *testing.T) {
	cp := []byte(specCheckpoint + "\n— example.com/behind-the-sofa Az3grlgtzPICa5OS8npVmf1Myq/5IZniMp+ZJurmRDeOoRDe4URYN7u5/Zhcyv2q1gGzGku9nTo+zyWE+xeMcTOAYQ8=\n")
	proof := sumtlog.TreeProof{{1}, {2}}
	body := AddCheckpointRequest(20852014, proof, cp)
	want := "old 20852014\nAQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nAgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n\n" + string(cp)
	if string(body) != want {
		t.Fatalf("body:\n%s", body)
	}
	old, p, got, err := ParseAddCheckpointRequest(body)
	if err != nil || old != 20852014 || len(p) != 2 || p[1] != proof[1] || !bytes.Equal(got, cp) {
		t.Fatalf("round trip: %v %d %v", err, old, p)
	}
	if old, p, _, err := ParseAddCheckpointRequest([]byte("old 0\n\n" + string(cp))); err != nil || old != 0 || len(p) != 0 {
		t.Fatalf("an empty proof: %v", err)
	}
	h := "AQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"
	for _, bad := range []string{
		"old 01\n\n", "old -1\n\n", "old +1\n\n", "old\n\n", "new 1\n\n", "old 1\n",
		"old 1\nAQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB=\n\n", // non-canonical base64
		"old 1\nAQAA\n\n",
		"old 1\n" + strings.Repeat(h, 64) + "\n",
	} {
		if _, _, _, err := ParseAddCheckpointRequest([]byte(bad + string(cp))); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, _, _, err := ParseAddCheckpointRequest([]byte("old 1\n" + strings.Repeat(h, 63) + "\n" + string(cp))); err != nil {
		t.Errorf("63 proof lines: %v", err)
	}
}

func TestParseCheckpointText(t *testing.T) {
	if cp, err := ParseCheckpointText(specCheckpoint + "ext\n"); err != nil || cp.Size != 20852163 {
		t.Fatalf("%v %+v", err, cp)
	}
	for _, bad := range []string{
		"o\n1\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "o\n01\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n",
		"o\n1\nAAAA\n", "o\n1\n", "o\n1\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n\nx\n",
	} {
		if _, err := ParseCheckpointText(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Made with filippo.io/torchwood v0.10.0's NewCosignatureSigner (see TestCosignatureFromAnotherImplementation).
const (
	torchwoodVKey = "witness.example/torchwood+1e63fabb+BBl/ayPhbIUyxqvIOPrNXqeJvgx2spIDNAOb+os9No1h"
	torchwoodLine = "— witness.example/torchwood HmP6uwAAAABrDSfswEWn6kdhnExcyDj1X7KieFpI6Grt6cZpcoZndxMZMzEY7xO9G7uhHu9sLLrvbolaY3sYqtHVrIU27pbEDi5dCw==\n"
)
