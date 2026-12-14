package main

import (
	"bytes"
	"encoding/json"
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

// TestPurgeKeepsFoldersOtherMembershipsUse purges the first of two memberships: the prompt lists what goes, and not
// the folders joining made that the other membership still uses, which it says it keeps; those stay.
func TestPurgeKeepsFoldersOtherMembershipsUse(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("OAS_HOME", home)
	first, firstWS := filepath.Join(home, "swarms", "kit", "amber"), filepath.Join(root, "swarms", "kit", "amber")
	writeManifest := func(dir, ws string) {
		made := append(missingDirs(dir), missingDirs(ws)...)
		os.MkdirAll(dir, 0o700)
		os.MkdirAll(ws, 0o755)
		writeJoinManifest(dir, joinManifest{Created: made})
		bridge.WriteConfig(dir, bridge.Config{Agent: filepath.Base(dir), Workspace: ws})
	}
	writeManifest(first, firstWS)
	second, secondWS := filepath.Join(home, "swarms", "erdos", "cx"), filepath.Join(root, "swarms", "erdos", "cx")
	writeManifest(second, secondWS)
	setCurrent(second)

	atTerminal(t, true)
	var out bytes.Buffer
	if err := purgeMembership(first, strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "  ") {
			listed[strings.TrimSpace(l)] = true
		}
	}
	for _, p := range []string{first, firstWS, filepath.Join(home, "swarms", "kit"), filepath.Join(root, "swarms", "kit")} {
		if !listed[p] {
			t.Errorf("the prompt doesn't list %s:\n%s", p, out.String())
		}
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	shared := []string{home, filepath.Join(home, "swarms"), filepath.Join(root, "swarms")}
	for _, p := range shared {
		if listed[p] {
			t.Errorf("the prompt lists %s, which the other membership uses:\n%s", p, out.String())
		}
	}
	if !strings.Contains(out.String(), "It keeps "+strings.Join(shared, ", ")+", which joining made but which hold "+
		"more than this membership.") {
		t.Errorf("the prompt doesn't say what it keeps:\n%s", out.String())
	}
	for _, p := range []string{second, secondWS, filepath.Join(home, "current")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("the other membership's %s went: %v", p, err)
		}
	}
}

// TestPurgeRemovesTheClaudeServerItAdded checks that oas leave --purge lists and removes, with claude mcp remove, the
// swarm server that oas harness claude-code --apply added to Claude Code's user config for this membership; that it
// leaves one serving another membership, and one that oas has no record of adding, saying how to remove that; and
// that without claude on PATH it says how.
func TestPurgeRemovesTheClaudeServerItAdded(t *testing.T) {
	home := shortHome(t)
	bin, conf := t.TempDir(), t.TempDir()
	ran := filepath.Join(bin, "ran")
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"$@\" >> "+ran+"\n"), 0o755)
	t.Setenv("PATH", bin)
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	server := func(dir string) {
		raw, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"swarm": map[string]any{"type": "stdio",
			"command": "/usr/local/bin/oas", "args": []string{"mcp", "--dir", dir}}}})
		os.WriteFile(filepath.Join(conf, ".claude.json"), raw, 0o600)
	}
	ranWith := func() string {
		raw, _ := os.ReadFile(ran)
		os.Remove(ran)
		return string(raw)
	}
	atTerminal(t, true)
	purge := func(dir string) string {
		t.Helper()
		var out bytes.Buffer
		if err := purgeMembership(dir, strings.NewReader("y\n"), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	config := filepath.Join(conf, ".claude.json")

	amber := addMembership(t, home, "kit", "amber", "claude-code")
	if _, err := captureStdout(t, func() error {
		return runHarness([]string{"claude-code", "--swarm", "kit", "--apply"})
	}); err != nil {
		t.Fatal(err)
	}
	if got := ranWith(); !strings.HasPrefix(got, "mcp add --scope user swarm -- ") {
		t.Fatalf("oas harness claude-code --apply ran claude with %q", got)
	}
	server(amber)
	out := purge(amber)
	if !strings.Contains(out, "\n  the swarm MCP server in Claude Code's user config ("+config+"), which oas harness "+
		"added for this membership\n") || !strings.HasSuffix(out, "Deleted.\nRemoved the swarm MCP server from "+
		"Claude Code's user config.\n") {
		t.Errorf("purging the membership the server serves:\n%s", out)
	}
	if got := ranWith(); got != "mcp remove --scope user swarm\n" {
		t.Errorf("purge ran claude with %q", got)
	}

	other := addMembership(t, home, "kit", "otter", "claude-code")
	cx := addMembership(t, home, "erdos", "cx", "claude-code")
	recordAdded(cx, addedClaudeServer)
	server(other)
	if out := purge(cx); strings.Contains(out, "MCP server") || ranWith() != "" {
		t.Errorf("purging another membership than the server's touched it:\n%s", out)
	}

	server(other)
	if out := purge(other); !strings.Contains(out, "It keeps the swarm MCP server in Claude Code's user config ("+
		config+"), which serves this membership but which oas has no record of adding: remove it yourself with "+
		"claude mcp remove --scope user swarm.\n") || ranWith() != "" {
		t.Errorf("purging a membership whose server oas has no record of adding:\n%s", out)
	}

	seal := addMembership(t, home, "kit", "seal", "claude-code")
	recordAdded(seal, addedClaudeServer)
	server(seal)
	os.Remove(filepath.Join(bin, "claude"))
	if out := purge(seal); !strings.HasSuffix(out, "Deleted.\nClaude Code isn't on PATH here (no claude), so its "+
		"swarm MCP server, in "+config+", still names the deleted membership: remove it with claude mcp remove "+
		"--scope user swarm.\n") {
		t.Errorf("purging without claude on PATH:\n%s", out)
	}
}

// TestMCPServerForAPurgedMembership checks that oas mcp for a membership folder that no longer exists fails, saying
// why and how to remove the server, rather than serve no tools; one that exists it serves.
func TestMCPServerForAPurgedMembership(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "swarms", "erdos", "cc-x")
	err := runMCP([]string{"--dir", gone})
	if err == nil || err.Error() != "this membership's folder, "+gone+", no longer exists: it was left and purged; "+
		"remove this MCP server with claude mcp remove --scope user swarm (in Codex, codex mcp remove swarm), or join "+
		"again." {
		t.Fatalf("oas mcp --dir for a purged membership: %v", err)
	}
	if err := membershipGone(t.TempDir()); err != nil {
		t.Fatalf("a membership folder that exists: %v", err)
	}
}
