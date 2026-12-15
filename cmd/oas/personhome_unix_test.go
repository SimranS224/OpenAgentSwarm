//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPersonHomeOwned checks a person home only its user can write: init takes write from others, and every command
// refuses a home or a file others can write, or a link in it. A home someone else can write is one where they swap
// the key a routine bind binds; the person sees the swap in bind's summary, and signs only after typing the code it shows.
func TestPersonHomeOwned(t *testing.T) {
	w := newPersonWorld(t)
	home := w.as("person")
	if err := os.MkdirAll(home, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(home, 0o777)
	if err := personInit(io.Discard, false, false, true, false, "", ""); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(home); fi.Mode().Perm() != 0o700 {
		t.Fatalf("init left the home %v", fi.Mode().Perm())
	}
	w.attach(w.bind(pSwarm, pFounder, true, "", false, false))
	w.reachable = true
	bind := func() (string, error) {
		var out bytes.Buffer
		w.typing("no")
		err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil)
		return out.String(), err
	}
	for _, c := range []struct {
		name, want string
		do, undo   func()
	}{
		{"the home writable by its group", "writable by others", func() { os.Chmod(home, 0o770) },
			func() { os.Chmod(home, 0o700) }},
		{"person.json writable by others", "writable by others",
			func() { os.Chmod(filepath.Join(home, "person.json"), 0o606) },
			func() { os.Chmod(filepath.Join(home, "person.json"), 0o600) }},
		{"a link in the home", "is a link", func() { os.Symlink(w.home, filepath.Join(home, "elsewhere")) },
			func() { os.Remove(filepath.Join(home, "elsewhere")) }},
	} {
		c.do()
		if _, err := bind(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: bind says %v", c.name, err)
		}
		if err := personStatus(io.Discard, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: status says %v", c.name, err)
		}
		c.undo()
	}
	signs := w.keygen.signs()

	// Someone with the person's own rights swaps their key in as key, files the person's as retired, and mends
	// person.json: bind shows the key it would bind, and signs nothing unless the person types the code it shows.
	rec, _ := readPersonRecord(home)
	real := rec.Key
	attacker := filepath.Join(w.home, "attacker")
	os.MkdirAll(attacker, 0o700)
	if _, err := w.keygen.run(keygenCall{args: []string{"-t", "ed25519", "-f", filepath.Join(attacker, "k")}}); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"", ".pub"} {
		os.Rename(filepath.Join(home, "key"+ext), filepath.Join(home, "retired-1"+ext))
		raw, _ := os.ReadFile(filepath.Join(attacker, "k"+ext))
		os.WriteFile(filepath.Join(home, "key"+ext), raw, 0o600)
	}
	theirs, _ := readPublicKey(filepath.Join(attacker, "k.pub"))
	rec.Key, rec.Retired = theirs, []string{real}
	raw, _ := json.Marshal(rec)
	os.WriteFile(filepath.Join(home, "person.json"), raw, 0o600)
	var out bytes.Buffer
	term := w.typing("no")
	err := personBind(&out, pSwarm, pFounder, false, "", false, false, "", nil)
	if shown := term.shown.String(); !errors.Is(err, errSaid) || !strings.Contains(shown, "That isn't the code: nothing was signed") ||
		!strings.Contains(shown, fingerprintOf(theirs)+" (a key in a file), in place of "+fingerprintOf(real)) {
		t.Fatalf("bind of a swapped key: %v\n%s", err, shown)
	}
	if w.keygen.signs() != signs {
		t.Fatalf("ssh-keygen signed before the person typed the code")
	}
}
