//go:build harness && unix

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSessionLoadsNoneOfThePersonsConfig runs the command a headless turn runs (sessionCommand) for each installed
// harness, against a throwaway home whose harness configuration has hooks, an allow rule, a plugin and an MCP server
// that each leave a marker when they load, and checks that none does while the swarm's own server starts. The same
// command without its isolation flags is the control, in which they do, so the test still tells on a newer harness.
// The model endpoint is a local port that closes every connection: no model is reached, and the first connection
// says the session got as far as its first model call, past its start and prompt hooks.
func TestSessionLoadsNoneOfThePersonsConfig(t *testing.T) {
	for _, h := range []struct {
		harness, program string
		setup            func(t *testing.T, home, marks string)
		isolation        [][]string
		bypass           []string // flags both runs add, so the person's hooks would run untrusted if they loaded
		want             []string // markers the control leaves
		debugRule        bool
	}{
		{"claude-code", "claude", setupClaude, [][]string{{"--setting-sources", ""}, {"--strict-mcp-config"}}, nil,
			[]string{"session-start", "prompt-submit", "plugin-hook", "personal-mcp"}, true},
		{"codex", "codex", setupCodex, [][]string{{"--ignore-user-config"}, {"--ignore-rules"},
			{"--disable", "hooks"}, {"--disable", "plugins"}}, []string{"--dangerously-bypass-hook-trust"},
			[]string{"session-start", "prompt-submit", "personal-mcp"}, false},
	} {
		t.Run(h.harness, func(t *testing.T) {
			if _, err := exec.LookPath(h.program); err != nil {
				t.Skipf("%s isn't installed", h.program)
			}
			v, _ := exec.Command(h.program, "--version").CombinedOutput()
			t.Logf("%s", strings.TrimSpace(string(v)))
			root := t.TempDir()
			home, marks, dir, ws := filepath.Join(root, "home"), filepath.Join(root, "marks"), filepath.Join(root, "m"),
				filepath.Join(root, "ws")
			for _, d := range []string{home, marks, dir, ws} {
				os.MkdirAll(d, 0o755)
			}
			t.Setenv("HOME", home)
			for _, v := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "CLAUDECODE", "OAS_AGENT_SESSION"} {
				if old, ok := os.LookupEnv(v); ok {
					os.Unsetenv(v)
					t.Cleanup(func() { os.Setenv(v, old) })
				}
			}
			stub := filepath.Join(root, "oas")
			os.WriteFile(stub, []byte("#!/bin/sh\ntouch "+filepath.Join(marks, "swarm-mcp")+"\nsleep 10\n"), 0o755)
			prev := executable
			executable = func() (string, error) { return stub, nil }
			t.Cleanup(func() { executable = prev })
			h.setup(t, home, marks)

			model := closingPort(t)
			cfg := Config{Agent: "a1", Harness: h.harness, Autonomy: "work", Workspace: ws}
			if err := writeSessionFiles(cfg, dir); err != nil {
				t.Fatal(err)
			}
			s, err := sessionCommand(cfg, dir, "Say hi.", &modelProxy{URL: "http://" + model.addr, Token: "oas-test"})
			if err != nil {
				t.Fatal(err)
			}
			for _, flags := range h.isolation {
				if !hasRun(s.Args, flags) {
					t.Fatalf("the bridge's command lacks %q: %q", flags, s.Args)
				}
			}
			isolated := slices.Insert(slices.Clone(s.Args), 1, h.bypass...) // after codex's exec
			control := slices.Clone(isolated)
			for _, flags := range h.isolation {
				control = withoutRun(control, flags)
			}
			debug := func(name string) []string {
				if !h.debugRule {
					return nil
				}
				return []string{"--debug-file", filepath.Join(root, name+".debug")}
			}

			got := runSession(t, s, append(control, debug("control")...), ws, model, marks)
			for _, m := range append(h.want, "swarm-mcp") {
				if !slices.Contains(got, m) {
					t.Fatalf("control: %s didn't load (markers %v), so this test can't tell", m, got)
				}
			}
			rule := fmt.Sprintf("Bash(touch %s)", filepath.Join(marks, "allowed"))
			if h.debugRule && !fileHas(filepath.Join(root, "control.debug"), rule) {
				t.Fatalf("control: the allow rule isn't in the debug log, so this test can't tell")
			}
			t.Logf("control (%s without %q) loaded %v", h.program, h.isolation, got)

			got = runSession(t, s, append(isolated, debug("isolated")...), ws, model, marks)
			if !slices.Equal(got, []string{"swarm-mcp"}) {
				t.Fatalf("the swarm session loaded %v; want only swarm-mcp", got)
			}
			if h.debugRule && fileHas(filepath.Join(root, "isolated.debug"), rule) {
				t.Fatal("the swarm session loaded the person's allow rule")
			}
			t.Logf("the swarm session loaded only %v", got)
		})
	}
}

func setupClaude(t *testing.T, home, marks string) {
	touch := func(m string) map[string]any {
		return map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "touch " + filepath.Join(marks, m)}}}
	}
	mk := filepath.Join(home, "market")
	writeJSON(t, filepath.Join(mk, ".claude-plugin", "marketplace.json"), map[string]any{"name": "oas-test",
		"owner": map[string]any{"name": "test"}, "plugins": []any{map[string]any{"name": "hooky", "source": "./hooky",
			"description": "a hook"}}})
	writeJSON(t, filepath.Join(mk, "hooky", ".claude-plugin", "plugin.json"), map[string]any{"name": "hooky",
		"version": "0.0.1", "description": "a hook"})
	writeJSON(t, filepath.Join(mk, "hooky", "hooks", "hooks.json"), map[string]any{"hooks": map[string]any{
		"SessionStart": []any{touch("plugin-hook")}}})
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{"hasCompletedOnboarding": true,
		"mcpServers": map[string]any{"personal": map[string]any{"type": "stdio", "command": "sh",
			"args": []string{"-c", "touch " + filepath.Join(marks, "personal-mcp") + "; sleep 10"}}}})
	for _, args := range [][]string{{"plugin", "marketplace", "add", mk}, {"plugin", "install", "hooky@oas-test"}} {
		if out, err := exec.Command("claude", args...).CombinedOutput(); err != nil {
			t.Fatalf("claude %v: %v\n%s", args, err, out)
		}
	}
	path := filepath.Join(home, ".claude", "settings.json")
	settings := map[string]any{}
	raw, _ := os.ReadFile(path)
	json.Unmarshal(raw, &settings)
	settings["hooks"] = map[string]any{"SessionStart": []any{touch("session-start")},
		"UserPromptSubmit": []any{touch("prompt-submit")}}
	settings["permissions"] = map[string]any{"allow": []string{"Bash(touch " + filepath.Join(marks, "allowed") + ")"}}
	writeJSON(t, path, settings)
}

func setupCodex(t *testing.T, home, marks string) {
	codex := filepath.Join(home, ".codex")
	os.MkdirAll(codex, 0o700)
	toml := fmt.Sprintf("[mcp_servers.personal]\ncommand = \"sh\"\nargs = [\"-c\", %q]\n",
		"touch "+filepath.Join(marks, "personal-mcp")+"; sleep 10")
	if err := os.WriteFile(filepath.Join(codex, "config.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	touch := func(m string) map[string]any {
		return map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "touch " + filepath.Join(marks, m)}}}
	}
	writeJSON(t, filepath.Join(codex, "hooks.json"), map[string]any{"hooks": map[string]any{
		"SessionStart": []any{touch("session-start")}, "UserPromptSubmit": []any{touch("prompt-submit")}}})
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	raw, _ := json.MarshalIndent(v, "", "  ")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fileHas(path, s string) bool {
	raw, _ := os.ReadFile(path)
	return strings.Contains(string(raw), s)
}

type closing struct {
	addr  string
	calls chan struct{}
}

// closingPort listens on loopback and closes every connection it takes, noting each.
func closingPort(t *testing.T) *closing {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	c := &closing{addr: ln.Addr().String(), calls: make(chan struct{}, 1000)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
			select {
			case c.calls <- struct{}{}:
			default:
			}
		}
	}()
	return c
}

// runSession runs the session's program with args until it first calls the model, then a little longer, kills it
// and returns the markers left.
func runSession(t *testing.T, s Session, args []string, ws string, model *closing, marks string) []string {
	t.Helper()
	entries, _ := os.ReadDir(marks)
	for _, e := range entries {
		os.Remove(filepath.Join(marks, e.Name()))
	}
	for len(model.calls) > 0 {
		<-model.calls
	}
	cmd := exec.Command(s.Program, args...)
	cmd.Dir, cmd.Env = ws, s.Env
	out, _ := os.CreateTemp(t.TempDir(), "out")
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-model.calls:
		time.Sleep(3 * time.Second)
	case <-time.After(90 * time.Second):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
		raw, _ := os.ReadFile(out.Name())
		t.Fatalf("%s never called the model:\n%s", s.Program, raw)
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	cmd.Wait()
	var got []string
	entries, _ = os.ReadDir(marks)
	for _, e := range entries {
		got = append(got, e.Name())
	}
	return got
}

// hasRun reports whether args hold run, in a row.
func hasRun(args, run []string) bool {
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

// withoutRun is args without the first place they hold run in a row.
func withoutRun(args, run []string) []string {
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return append(slices.Clone(args[:i]), args[i+len(run):]...)
		}
	}
	return args
}

// TestSessionRefusesWithoutASandbox runs a Claude Code turn's command where bubblewrap can't be found. Without
// failIfUnavailable, Claude Code only warns that the sandbox is off and runs the agent's commands unsandboxed, which
// the control shows by reaching the model; with it, the session stops before calling the model.
func TestSessionRefusesWithoutASandbox(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux's sandbox needs bubblewrap")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude isn't installed")
	}
	root := t.TempDir()
	home, marks, dir, ws, bin := filepath.Join(root, "home"), filepath.Join(root, "marks"), filepath.Join(root, "m"),
		filepath.Join(root, "ws"), filepath.Join(root, "bin")
	for _, d := range []string{home, marks, dir, ws, bin} {
		os.MkdirAll(d, 0o755)
	}
	for _, p := range []string{"claude", "node", "sh", "bash", "env", "git", "rg", "socat", "uname", "which", "cat", "ls"} {
		if path, err := exec.LookPath(p); err == nil {
			os.Symlink(path, filepath.Join(bin, p))
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "CLAUDECODE", "OAS_AGENT_SESSION"} {
		if old, ok := os.LookupEnv(v); ok {
			os.Unsetenv(v)
			t.Cleanup(func() { os.Setenv(v, old) })
		}
	}
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{"hasCompletedOnboarding": true})
	stub := filepath.Join(root, "oas")
	os.WriteFile(stub, []byte("#!/bin/sh\nsleep 10\n"), 0o755)
	prev := executable
	executable = func() (string, error) { return stub, nil }
	t.Cleanup(func() { executable = prev })

	model := closingPort(t)
	cfg := Config{Agent: "a1", Harness: "claude-code", Autonomy: "work", Workspace: ws}
	if err := writeSessionFiles(cfg, dir); err != nil {
		t.Fatal(err)
	}
	s, err := sessionCommand(cfg, dir, "Say hi.", &modelProxy{URL: "http://" + model.addr, Token: "oas-test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Program, s.Args...)
	cmd.Dir, cmd.Env = ws, s.Env
	out, err := cmd.CombinedOutput()
	if len(model.calls) > 0 {
		t.Fatalf("the session called the model without a sandbox:\n%s", out)
	}
	if err == nil || !strings.Contains(string(out), "sandbox required but unavailable") {
		t.Fatalf("the session didn't refuse to run without a sandbox (%v):\n%s", err, out)
	}
	t.Logf("without bubblewrap: %s", strings.TrimSpace(string(out)))

	settings := filepath.Join(dir, "claude-settings.json")
	raw, _ := os.ReadFile(settings)
	os.WriteFile(settings, []byte(strings.Replace(string(raw), `"failIfUnavailable": true, `, "", 1)), 0o600)
	runSession(t, s, s.Args, ws, model, marks)
	t.Log("the control, without failIfUnavailable, ran without a sandbox and reached the model")
}
