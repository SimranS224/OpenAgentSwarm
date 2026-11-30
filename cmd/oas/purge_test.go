package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestLeavePurgeRemovesWhatJoiningMade joins (as far as the folders go) and purges: what join made goes, a folder
// that was there before stays with the person's own files, nothing goes without a yes at the terminal.
func TestLeavePurgeRemovesWhatJoiningMade(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("OAS_HOME", home)
	before := filepath.Join(root, "projects") // the person's own folder, the workspace's parent
	os.MkdirAll(before, 0o755)
	os.WriteFile(filepath.Join(before, "mine.txt"), []byte("keep"), 0o644)
	dir := filepath.Join(home, "swarms", "kit", "amber")
	ws := filepath.Join(before, "kit", "amber")
	made := append(missingDirs(dir), missingDirs(ws)...)
	os.MkdirAll(dir, 0o700)
	writeJoinManifest(dir, joinManifest{Created: made})
	os.MkdirAll(ws, 0o755)
	bridge.WriteConfig(dir, bridge.Config{Agent: "amber", Workspace: ws})
	os.WriteFile(filepath.Join(ws, "work.py"), []byte("x"), 0o644)
	setCurrent(dir)

	atTerminal(t, false)
	if err := purgeMembership(dir, strings.NewReader("y\n"), &bytes.Buffer{}); err == nil {
		t.Fatal("purged without the person at a terminal")
	}
	atTerminal(t, true)
	var out bytes.Buffer
	purgeMembership(dir, strings.NewReader("n\n"), &out)
	if _, err := os.Stat(dir); err != nil || !strings.Contains(out.String(), "Nothing deleted") {
		t.Fatalf("a no deleted something: %v %s", err, out.String())
	}
	out.Reset()
	if err := purgeMembership(dir, strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{dir, ws, filepath.Join(before, "kit"), home} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s is still there:\n%s", gone, out.String())
		}
	}
	if raw, err := os.ReadFile(filepath.Join(before, "mine.txt")); err != nil || string(raw) != "keep" {
		t.Fatalf("the person's own file went: %v", err)
	}
}
