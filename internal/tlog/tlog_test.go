package tlog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	sumtlog "golang.org/x/mod/sumdb/tlog"
)

func signer(t *testing.T, name string) *Signer {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, err := NewSigner(name, priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCosignersCountsKeysNotNames(t *testing.T) {
	host, w1, w2 := signer(t, "host"), signer(t, "w1"), signer(t, "w2")
	impostor := signer(t, "w2") // takes w2's name with another key
	cp, err := host.Checkpoint("origin", 3, sumtlog.Hash{1})
	if err != nil {
		t.Fatal(err)
	}
	by1, _ := w1.Cosign(cp)
	by2, _ := w2.Cosign(cp)
	fake, _ := impostor.Cosign(cp)
	vkeys := []string{w1.VKey, w2.VKey}
	merged := MergeCosignatures(cp, by1, by2, by1)
	if n := Cosigners(merged, vkeys); n != 2 {
		t.Fatalf("both witnesses cosigned; counted %d", n)
	}
	if n := Cosigners(MergeCosignatures(cp, by1, fake), vkeys); n != 1 {
		t.Fatalf("a signature under w2's name with another key counted: %d", n)
	}
	other, _ := host.Checkpoint("origin", 4, sumtlog.Hash{2})
	stray, _ := w2.Cosign(other)
	if n := Cosigners(MergeCosignatures(cp, stray), vkeys); n != 0 {
		t.Fatalf("a cosignature of another checkpoint was merged in: %d", n)
	}
	if _, err := ParseCheckpoint(merged, host.VKey); err != nil {
		t.Fatalf("the merged note doesn't parse: %v", err)
	}
}

func TestTreeMatchesTreeRoot(t *testing.T) {
	var tree Tree
	var leaves [][]byte
	for i := 0; i < 70; i++ {
		leaf := LeafFor([]byte{byte(i), byte(i >> 8)})
		leaves = append(leaves, leaf)
		if err := tree.Add(leaf); err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{0, 1, i / 2, i + 1} {
			want, _ := TreeRoot(leaves[:n])
			got, err := tree.Root(int64(n))
			if err != nil || got != want {
				t.Fatalf("size %d after %d leaves: %v %x, want %x", n, i+1, err, got, want)
			}
		}
	}
	if _, err := tree.Root(71); err == nil {
		t.Fatal("a root past the leaves held")
	}
}

// An append that fails and can't be taken back out may have left part of a leaf in the file, so the log refuses
// every append until it is reopened, even once the file takes writes again; the reopened log holds only the entries
// that were appended whole.
func TestFailedAppendLeavesWholeEntries(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	leaf := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	if _, err := l.Append(leaf(1)); err != nil {
		t.Fatal(err)
	}
	// A file that takes no writes, as a disk that has failed.
	ro, err := os.Open(filepath.Join(dir, "leaves"))
	if err != nil {
		t.Fatal(err)
	}
	l.f.Close()
	l.f = ro
	if _, err := l.Append(leaf(2)); err == nil {
		t.Fatal("an append to a file that takes no writes succeeded")
	}
	ro.Close()
	if l.f, err = os.OpenFile(filepath.Join(dir, "leaves"), os.O_WRONLY|os.O_APPEND, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(leaf(3)); err == nil {
		t.Fatal("an append after an append that couldn't be undone succeeded")
	}
	if l.Size() != 1 {
		t.Fatalf("the log holds %d entries, want 1", l.Size())
	}
	l.Close()
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Size() != 1 || !bytes.Equal(again.Leaf(0), leaf(1)) {
		t.Fatalf("reopened, the log holds %d entries", again.Size())
	}
	if _, err := again.Append(leaf(4)); err != nil || again.Size() != 2 {
		t.Fatalf("the reopened log doesn't take entries: %v", err)
	}
}
