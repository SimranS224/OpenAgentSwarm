package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// addMembership writes a membership's config under OAS_HOME, as join does, and returns its folder.
func addMembership(t *testing.T, home, swarm, agent, harness string) string {
	t.Helper()
	dir := filepath.Join(home, "swarms", swarm, agent)
	os.MkdirAll(dir, 0o700)
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: agent, Harness: harness, SwarmURL: "http://127.0.0.1:1/s/" +
		swarm, Workspace: filepath.Join(home, "ws", agent)}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeBridge serves the socket API for the membership in dir with handler, until the test ends.
func fakeBridge(t *testing.T, dir string, handler http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
}

// shortHome is an OAS_HOME short enough for a socket path on macOS.
func shortHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("", "oas-n")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("OAS_HOME", home)
	return home
}

// TestHarnessSaysWhatIsntInstalled checks oas harness --apply, and the next step oas join prints, with the harness's
// program not on PATH: they name the harness and what to do, not exec's error.
func TestHarnessSaysWhatIsntInstalled(t *testing.T) {
	home := shortHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	cx := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	addMembership(t, home, "kit", "amber", "claude-code")
	for _, c := range []struct{ harness, swarm, want string }{
		{"codex", "erdos", "Codex isn't installed (no codex on PATH): install it, or join with another --harness"},
		{"claude-code", "kit", "Claude Code isn't installed (no claude on PATH): install it, or join with another " +
			"--harness"},
	} {
		_, err := captureStdout(t, func() error { return runHarness([]string{c.harness, "--swarm", c.swarm, "--apply"}) })
		if err == nil || err.Error() != c.want {
			t.Errorf("oas harness %s --apply: %v, want %q", c.harness, err, c.want)
		}
	}
	if hint := harnessHint("codex", cx); !strings.HasPrefix(hint, "Codex isn't installed (no codex on PATH): "+
		"install it, then oas harness codex --apply") {
		t.Errorf("join's next step without codex: %s", hint)
	}
	os.WriteFile(filepath.Join(os.Getenv("PATH"), "codex"), []byte("#!/bin/sh\n"), 0o755)
	if hint := harnessHint("codex", cx); !strings.HasPrefix(hint, "oas harness codex --apply") {
		t.Errorf("join's next step with codex: %s", hint)
	}
}

// TestClaudeCodeHoldsOneSwarm checks oas harness claude-code when Claude Code's user config already has a swarm
// server: for another membership it says which, that Claude Code holds one per user, and how to move it or use
// another harness, without running claude; for this membership it says it's set up; for one that follows the current
// membership, that oas use switches it; for a membership that's gone, to remove it. With none, it runs claude mcp add.
func TestClaudeCodeHoldsOneSwarm(t *testing.T) {
	home := shortHome(t)
	bin, conf := t.TempDir(), t.TempDir()
	ran := filepath.Join(bin, "ran")
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"$@\" >> "+ran+"\n"), 0o755)
	t.Setenv("PATH", bin)
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	amber := addMembership(t, home, "kit", "amber", "claude-code")
	addMembership(t, home, "erdos", "cc-newcomer", "claude-code")
	server := func(args ...string) {
		raw, _ := json.Marshal(map[string]any{"numStartups": 3, "mcpServers": map[string]any{
			"swarm": map[string]any{"type": "stdio", "command": "/usr/local/bin/oas", "args": args}}})
		os.WriteFile(filepath.Join(conf, ".claude.json"), raw, 0o600)
	}
	harness := func(swarm string) (string, error) {
		return captureStdout(t, func() error { return runHarness([]string{"claude-code", "--swarm", swarm, "--apply"}) })
	}

	server("mcp", "--dir", amber)
	_, err := harness("erdos")
	for _, want := range []string{"serves kit as amber", "Claude Code holds one swarm's tools per user",
		"claude mcp remove --scope user swarm, then oas harness claude-code --apply --swarm erdos --agent cc-newcomer",
		"oas harness codex --apply --swarm erdos --agent cc-newcomer"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a second membership: %v; want %q in it", err, want)
		}
	}
	out, err := harness("kit")
	if err != nil || !strings.Contains(out, "already serve this membership (kit as amber)") {
		t.Errorf("the membership it serves: %v, %q", err, out)
	}
	server("mcp")
	setCurrent(amber)
	if _, err := harness("erdos"); err == nil || !strings.Contains(err.Error(), "oas use erdos --agent cc-newcomer") {
		t.Errorf("a server that follows the current membership: %v", err)
	}
	if out, err := harness("kit"); err != nil || !strings.Contains(out, "already serve this membership") {
		t.Errorf("a server that follows the current membership, which this is: %v, %q", err, out)
	}
	server("mcp", "--dir", filepath.Join(home, "swarms", "old", "gone"))
	if _, err := harness("erdos"); err == nil || !strings.Contains(err.Error(), "isn't a membership any more") {
		t.Errorf("a server for a membership that's gone: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("claude ran while its swarm server was taken")
	}

	os.WriteFile(filepath.Join(conf, ".claude.json"), []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0o600)
	if _, err := harness("erdos"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(ran); !strings.HasPrefix(string(raw), "mcp add --scope user swarm -- ") {
		t.Fatalf("with no swarm server, claude ran with %q", raw)
	}
}

// TestRepoCommandsSayTheyWaitOnARebuild checks that oas repo list, waiting while the bridge rebuilds a repository
// from its bundles, says so on stderr and then how far it has got, and keeps stdout for its answer.
func TestRepoCommandsSayTheyWaitOnARebuild(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	pollWas, everyWas := rebuildPoll, rebuildEvery
	rebuildPoll, rebuildEvery = 20*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { rebuildPoll, rebuildEvery = pollWas, everyWas })
	var done atomic.Int64
	fakeBridge(t, dir, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos":
			time.Sleep(400 * time.Millisecond)
			fmt.Fprint(w, `[{"name":"lib","head":"ab","steps":1401,"rebuilt":true}]`)
		case "/status":
			fmt.Fprintf(w, `{"repo_rebuild":{"repo":"lib","done":%d,"steps":1401}}`, done.Add(100))
		}
	})
	r, w, _ := os.Pipe()
	prev := os.Stderr
	os.Stderr = w
	got := make(chan string)
	go func() { raw, _ := io.ReadAll(r); got <- string(raw) }()
	out, err := captureStdout(t, func() error { return runMember("repo", []string{"list", "--dir", dir, "--json"}) })
	os.Stderr = prev
	w.Close()
	said := <-got
	if err != nil || !strings.Contains(out, `"lib"`) {
		t.Fatalf("oas repo list: %v %q", err, out)
	}
	if !strings.HasPrefix(said, "rebuilding the swarm's repository lib from its 1,401 bundles (100 applied so far); "+
		"a first rebuild takes a few minutes\n") || !strings.Contains(said, " of 1,401 bundles applied\n") {
		t.Fatalf("oas repo list said on stderr:\n%s", said)
	}
}

// TestRepoCommandsSayWhenOnlyNewBundlesApply checks that oas repo sync, waiting while the bridge applies the bundles of
// steps accepted since it last rebuilt a repository, says it is updating it and how many bundles are new, not that a
// first rebuild is under way.
func TestRepoCommandsSayWhenOnlyNewBundlesApply(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	pollWas, everyWas := rebuildPoll, rebuildEvery
	rebuildPoll, rebuildEvery = 20*time.Millisecond, time.Hour
	t.Cleanup(func() { rebuildPoll, rebuildEvery = pollWas, everyWas })
	fakeBridge(t, dir, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repo/sync":
			time.Sleep(200 * time.Millisecond)
			fmt.Fprint(w, `{"dir":"/w/lib","head":"ab","steps":1467}`)
		case "/status":
			fmt.Fprint(w, `{"repo_rebuild":{"repo":"lib","done":1300,"steps":1467,"kept":1256}}`)
		}
	})
	r, w, _ := os.Pipe()
	prev := os.Stderr
	os.Stderr = w
	got := make(chan string)
	go func() { raw, _ := io.ReadAll(r); got <- string(raw) }()
	_, err := captureStdout(t, func() error { return runMember("repo", []string{"sync", "lib", "--dir", dir, "--json"}) })
	os.Stderr = prev
	w.Close()
	said := <-got
	if err != nil || said != "updating the swarm's repository lib: 211 of its 1,467 bundles are new here (1,300 "+
		"applied so far); the bridge kept the others\n" {
		t.Fatalf("oas repo sync: %v, and on stderr:\n%s", err, said)
	}
}

// TestLeavingWithTheBridgeStopped checks oas leave with the bridge stopped: it says the bridge posts the leave and to
// start it, rather than that the bridge isn't reachable; with --purge it says the swarm isn't told and what follows,
// then asks before deleting as usual.
func TestLeavingWithTheBridgeStopped(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	err := runMember("leave", []string{"--dir", dir})
	if err == nil || !strings.HasPrefix(err.Error(), "the bridge is stopped, and posting your leave to the swarm "+
		"needs it: run oas start, then oas leave again") || strings.Contains(err.Error(), "not reachable") {
		t.Fatalf("oas leave with the bridge stopped: %v", err)
	}
	atTerminal(t, true)
	was := stdin
	stdin = bufio.NewReader(strings.NewReader("n\n"))
	t.Cleanup(func() { stdin = was })
	out, err := captureStdout(t, func() error { return runMember("leave", []string{"--dir", dir, "--purge"}) })
	if err != nil || !strings.HasPrefix(out, "The bridge is stopped, so you're leaving offline: the swarm isn't "+
		"told") || !strings.Contains(out, "Nothing deleted") {
		t.Fatalf("oas leave --purge with the bridge stopped: %v\n%s", err, out)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("a no deleted the membership")
	}
}

// TestTaskCreateIDOnly checks oas task-create --id-only prints the new task's id alone, for a script, and JSON without.
func TestTaskCreateIDOnly(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "founder", "none")
	fakeBridge(t, dir, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"index":15,"id":"sha256:ab","task":"t-ab12"}`)
	})
	args := []string{"--dir", dir, "--title", "Check lemma 3", "--body", "…", "--criteria", "it builds"}
	out, err := captureStdout(t, func() error { return runMember("task-create", append(args, "--id-only")) })
	if err != nil || out != "t-ab12\n" {
		t.Fatalf("--id-only: %v %q", err, out)
	}
	out, err = captureStdout(t, func() error { return runMember("task-create", args) })
	var made map[string]any
	if err != nil || json.Unmarshal([]byte(out), &made) != nil || made["task"] != "t-ab12" {
		t.Fatalf("without --id-only, piped: %v %q", err, out)
	}
}
