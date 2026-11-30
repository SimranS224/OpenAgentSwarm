// Package tlog is a small append-only Merkle log in the C2SP tlog-tiles shape: RFC 6962 hashing (from Go's own
// sumdb implementation), signed-note checkpoints, and tiles served at C2SP paths. Entries are the 32-byte SHA-256
// commitments of signed swarm messages; the messages themselves are stored beside the log by hash.
package tlog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/mod/sumdb/note"
	sumtlog "golang.org/x/mod/sumdb/tlog"
)

// Log is a file-backed append-only log.
type Log struct {
	mu     sync.RWMutex
	dir    string
	f      *os.File
	leaves [][]byte
	hashes []sumtlog.Hash
}

// Open opens (or creates) a log in dir.
func Open(dir string) (*Log, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "leaves")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l := &Log{dir: dir}
	if len(raw)%32 != 0 {
		raw = raw[:len(raw)/32*32] // a torn final write: keep only whole entries
	}
	for i := 0; i+32 <= len(raw); i += 32 {
		if _, err := l.add(append([]byte(nil), raw[i:i+32]...)); err != nil {
			return nil, err
		}
	}
	l.f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	if _, err := l.f.Seek(int64(len(l.leaves))*32, 0); err != nil {
		return nil, err
	}
	if err := l.f.Truncate(int64(len(l.leaves)) * 32); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Log) add(leaf []byte) (int64, error) {
	n := int64(len(l.leaves))
	hs, err := sumtlog.StoredHashes(n, leaf, l.reader())
	if err != nil {
		return 0, err
	}
	l.leaves = append(l.leaves, leaf)
	l.hashes = append(l.hashes, hs...)
	return n, nil
}

func (l *Log) reader() sumtlog.HashReader {
	return sumtlog.HashReaderFunc(func(idx []int64) ([]sumtlog.Hash, error) {
		out := make([]sumtlog.Hash, len(idx))
		for i, x := range idx {
			if x >= int64(len(l.hashes)) {
				return nil, fmt.Errorf("hash %d not stored", x)
			}
			out[i] = l.hashes[x]
		}
		return out, nil
	})
}

// Append adds a 32-byte entry durably and returns its index.
func (l *Log) Append(leaf []byte) (int64, error) {
	if len(leaf) != 32 {
		return 0, errors.New("entries are 32-byte commitments")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.f.Write(leaf); err != nil {
		return 0, err
	}
	if err := l.f.Sync(); err != nil {
		return 0, err
	}
	return l.add(append([]byte(nil), leaf...))
}

// Size is the number of entries.
func (l *Log) Size() int64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return int64(len(l.leaves))
}

// Leaf returns entry i.
func (l *Log) Leaf(i int64) []byte {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.leaves[i]
}

// Root returns the RFC 6962 root of the first n entries.
func (l *Log) Root(n int64) (sumtlog.Hash, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return sumtlog.TreeHash(n, l.reader())
}

// ConsistencyProof proves the tree of size n extends the tree of size m.
func (l *Log) ConsistencyProof(n, m int64) (sumtlog.TreeProof, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return sumtlog.ProveTree(n, m, l.reader())
}

// Tile returns the bytes of a C2SP hash tile ("<L>/<N>[.p/<W>]") or entry bundle ("entries/<N>[.p/<W>]").
func (l *Log) Tile(path string) ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	level := "data"
	rest := path
	if strings.HasPrefix(path, "entries/") {
		rest = strings.TrimPrefix(path, "entries/")
	} else {
		i := strings.IndexByte(path, '/')
		if i < 0 {
			return nil, errors.New("bad tile path")
		}
		level, rest = path[:i], path[i+1:]
	}
	t, err := sumtlog.ParseTilePath("tile/8/" + level + "/" + rest)
	if err != nil {
		return nil, err
	}
	n := int64(len(l.leaves))
	if t.L == -1 {
		start := t.N << uint(t.H)
		if start+int64(t.W) > n {
			return nil, errors.New("tile beyond the log")
		}
		var out []byte
		for i := start; i < start+int64(t.W); i++ {
			out = binary.BigEndian.AppendUint16(out, uint16(len(l.leaves[i])))
			out = append(out, l.leaves[i]...)
		}
		return out, nil
	}
	return sumtlog.ReadTileData(t, l.reader())
}

// Checkpoints

// Signer signs checkpoints with an Ed25519 key in signed-note form.
type Signer struct {
	Name   string
	priv   ed25519.PrivateKey
	signer note.Signer
	VKey   string
}

// NewSigner wraps an Ed25519 key as a note signer named name.
func NewSigner(name string, priv ed25519.PrivateKey) (*Signer, error) {
	pub := priv.Public().(ed25519.PublicKey)
	vkey, err := note.NewEd25519VerifierKey(name, pub)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(vkey, "+")
	skey := "PRIVATE+KEY+" + name + "+" + parts[1] + "+" +
		base64.StdEncoding.EncodeToString(append([]byte{1}, priv.Seed()...))
	s, err := note.NewSigner(skey)
	if err != nil {
		return nil, err
	}
	return &Signer{Name: name, priv: priv, signer: s, VKey: vkey}, nil
}

// SignNote signs text (ending in a newline) as a signed note.
func (s *Signer) SignNote(text string) ([]byte, error) {
	return note.Sign(&note.Note{Text: text}, s.signer)
}

// OpenNote verifies a signed note against one verifier key and returns its text.
func OpenNote(signed []byte, vkey string) (string, error) {
	v, err := note.NewVerifier(vkey)
	if err != nil {
		return "", err
	}
	n, err := note.Open(signed, note.VerifierList(v))
	if err != nil {
		return "", err
	}
	return n.Text, nil
}

// Checkpoint formats and signs a C2SP checkpoint for origin at size n.
func (s *Signer) Checkpoint(origin string, n int64, root sumtlog.Hash, extra ...note.Signer) ([]byte, error) {
	body := fmt.Sprintf("%s\n%d\n%s\n", origin, n, base64.StdEncoding.EncodeToString(root[:]))
	return note.Sign(&note.Note{Text: body}, append([]note.Signer{s.signer}, extra...)...)
}

// Cosign adds this signer's signature to an already signed note, keeping the existing signatures.
func (s *Signer) Cosign(signed []byte) ([]byte, error) {
	n, err := note.Open(signed, note.VerifierList())
	if err == nil || n == nil {
		var unverified *note.UnverifiedNoteError
		if !errors.As(err, &unverified) {
			return nil, fmt.Errorf("can't open note: %v", err)
		}
		n = unverified.Note
	}
	sig, err := s.signer.Sign([]byte(n.Text))
	if err != nil {
		return nil, err
	}
	line := fmt.Sprintf("— %s %s\n", s.Name, base64.StdEncoding.EncodeToString(append(keyHashBytes(s.VKey), sig...)))
	return append(append([]byte(nil), signed...), line...), nil
}

func keyHashBytes(vkey string) []byte {
	parts := strings.Split(vkey, "+")
	h, _ := strconv.ParseUint(parts[1], 16, 32)
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(h))
	return b
}

// Checkpoint is a parsed, verified checkpoint.
type Checkpoint struct {
	Origin  string
	Size    int64
	Root    sumtlog.Hash
	Signers []string
	Text    string
}

// ParseCheckpoint verifies a checkpoint against the host key and any witness keys it can, and parses it.
func ParseCheckpoint(signed []byte, hostVKey string, witnessVKeys ...string) (*Checkpoint, error) {
	var vs []note.Verifier
	for _, k := range append([]string{hostVKey}, witnessVKeys...) {
		v, err := note.NewVerifier(k)
		if err != nil {
			return nil, err
		}
		vs = append(vs, v)
	}
	n, err := note.Open(signed, note.VerifierList(vs...))
	if err != nil {
		return nil, err
	}
	hostName := strings.SplitN(hostVKey, "+", 2)[0]
	cp := &Checkpoint{Text: n.Text}
	hostSigned := false
	for _, s := range n.Sigs {
		cp.Signers = append(cp.Signers, s.Name)
		if s.Name == hostName {
			hostSigned = true
		}
	}
	if !hostSigned {
		return nil, errors.New("checkpoint not signed by the host")
	}
	lines := strings.Split(strings.TrimSuffix(n.Text, "\n"), "\n")
	if len(lines) < 3 {
		return nil, errors.New("malformed checkpoint")
	}
	cp.Origin = lines[0]
	if cp.Size, err = strconv.ParseInt(lines[1], 10, 64); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(lines[2])
	if err != nil || len(raw) != 32 {
		return nil, errors.New("bad checkpoint root")
	}
	copy(cp.Root[:], raw)
	return cp, nil
}

// Cosigners counts the keys among vkeys that signed a note. It checks each key on its own, so a signer that takes a
// witness's name with another key never counts.
func Cosigners(signed []byte, vkeys []string) int {
	n := 0
	for _, k := range vkeys {
		v, err := note.NewVerifier(k)
		if err != nil {
			continue
		}
		if _, err := note.Open(signed, note.VerifierList(v)); err == nil {
			n++
		}
	}
	return n
}

// MergeCosignatures adds to a signed note the signature lines that each cosigned copy of it carries beyond the
// note itself, skipping copies that aren't extensions of it and lines it already has.
func MergeCosignatures(signed []byte, copies ...[]byte) []byte {
	out := append([]byte(nil), signed...)
	have := map[string]bool{}
	for _, l := range strings.SplitAfter(string(signed), "\n") {
		have[l] = true
	}
	for _, c := range copies {
		if !bytes.HasPrefix(c, signed) {
			continue
		}
		for _, l := range strings.SplitAfter(string(c[len(signed):]), "\n") {
			if strings.HasPrefix(l, "— ") && strings.HasSuffix(l, "\n") && !have[l] {
				have[l] = true
				out = append(out, l...)
			}
		}
	}
	return out
}

// Tree is an RFC 6962 tree held in memory and grown one leaf at a time, as a replica does: the root at any size it
// holds costs O(log n), where TreeRoot rehashes every leaf.
type Tree struct {
	hashes []sumtlog.Hash
	n      int64
}

func (t *Tree) reader() sumtlog.HashReader {
	return sumtlog.HashReaderFunc(func(idx []int64) ([]sumtlog.Hash, error) {
		out := make([]sumtlog.Hash, len(idx))
		for i, x := range idx {
			if x >= int64(len(t.hashes)) {
				return nil, fmt.Errorf("hash %d not stored", x)
			}
			out[i] = t.hashes[x]
		}
		return out, nil
	})
}

// Add appends a leaf.
func (t *Tree) Add(leaf []byte) error {
	hs, err := sumtlog.StoredHashes(t.n, leaf, t.reader())
	if err != nil {
		return err
	}
	t.hashes = append(t.hashes, hs...)
	t.n++
	return nil
}

// Size is the number of leaves.
func (t *Tree) Size() int64 { return t.n }

// Root is the root of the first n leaves.
func (t *Tree) Root(n int64) (sumtlog.Hash, error) {
	if n < 0 || n > t.n {
		return sumtlog.Hash{}, fmt.Errorf("the tree holds %d leaves, not %d", t.n, n)
	}
	return sumtlog.TreeHash(n, t.reader())
}

// TreeRoot computes the RFC 6962 root of a list of entries, for a bridge that holds the whole log.
func TreeRoot(leaves [][]byte) (sumtlog.Hash, error) {
	var hashes []sumtlog.Hash
	r := sumtlog.HashReaderFunc(func(idx []int64) ([]sumtlog.Hash, error) {
		out := make([]sumtlog.Hash, len(idx))
		for i, x := range idx {
			out[i] = hashes[x]
		}
		return out, nil
	})
	for i, leaf := range leaves {
		hs, err := sumtlog.StoredHashes(int64(i), leaf, r)
		if err != nil {
			return sumtlog.Hash{}, err
		}
		hashes = append(hashes, hs...)
	}
	return sumtlog.TreeHash(int64(len(leaves)), r)
}

// LeafFor is the log entry for a message's canonical bytes.
func LeafFor(canonical []byte) []byte {
	sum := sha256.Sum256(canonical)
	return sum[:]
}
