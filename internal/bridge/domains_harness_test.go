//go:build harness && unix

package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// claudeSession makes a throwaway home and membership for a Claude Code turn with cfg's domains, with a swarm MCP
// server that exits at once, and returns the command the bridge runs against the model at modelURL.
func claudeSession(t *testing.T, domains []string, modelURL string) (Session, string, string) {
	t.Helper()
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude isn't installed")
	}
	v, _ := exec.Command("claude", "--version").CombinedOutput()
	t.Logf("%s", strings.TrimSpace(string(v)))
	root := t.TempDir()
	home, dir, ws := filepath.Join(root, "home"), filepath.Join(root, "m"), filepath.Join(root, "ws")
	for _, d := range []string{home, dir, ws} {
		os.MkdirAll(d, 0o755)
	}
	t.Setenv("HOME", home)
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "CLAUDECODE", "OAS_AGENT_SESSION"} {
		if old, ok := os.LookupEnv(v); ok {
			os.Unsetenv(v)
			t.Cleanup(func() { os.Setenv(v, old) })
		}
	}
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{"hasCompletedOnboarding": true})
	stub := filepath.Join(root, "oas")
	os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	prev := executable
	executable = func() (string, error) { return stub, nil }
	t.Cleanup(func() { executable = prev })

	cfg := Config{Agent: "a1", Harness: "claude-code", Autonomy: "work", Workspace: ws, SandboxDomains: domains}
	if err := writeSessionFiles(cfg, dir); err != nil {
		t.Fatal(err)
	}
	s, err := sessionCommand(cfg, dir, "Say hi.", &modelProxy{URL: modelURL, Token: "oas-test"})
	if err != nil {
		t.Fatal(err)
	}
	return s, ws, dir
}

// untilTheModel runs the session until it first calls the model, exits or a minute and a half passes, and says
// whether it called the model and what it printed.
func untilTheModel(t *testing.T, s Session, ws string, model *closing) (bool, string) {
	t.Helper()
	for len(model.calls) > 0 {
		<-model.calls
	}
	cmd := exec.Command(s.Program, s.Args...)
	var out bytes.Buffer
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = ws, s.Env, &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	called := false
	select {
	case <-model.calls:
		called = true
		time.Sleep(time.Second)
	case <-exited:
	case <-time.After(90 * time.Second):
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	<-exited
	return called, out.String()
}

// TestSessionTakesItsDomains runs the command a Claude Code turn runs, with domains (a wildcard among them) in its
// settings, against a model port that closes every connection, and checks that Claude Code takes the settings: it
// gets as far as calling the model and says nothing about them. The control gives allowedDomains a string where a
// list belongs: Claude Code then says the settings did not load and refuses to start, so a setting it doesn't take
// shows.
func TestSessionTakesItsDomains(t *testing.T) {
	model := closingPort(t)
	s, ws, dir := claudeSession(t, []string{"github.com", "release.lean-lang.org", "*.githubusercontent.com"},
		"http://"+model.addr)
	called, out := untilTheModel(t, s, ws, model)
	if !called || strings.Contains(out, "did not load") || strings.Contains(out, "Refusing to start") {
		t.Fatalf("the session didn't take its settings (called the model: %v):\n%s", called, out)
	}
	t.Log("with the domains, the session started and called the model")

	path := filepath.Join(dir, "claude-settings.json")
	var settings map[string]any
	raw, _ := os.ReadFile(path)
	json.Unmarshal(raw, &settings)
	settings["sandbox"].(map[string]any)["network"].(map[string]any)["allowedDomains"] = "github.com"
	writeJSON(t, path, settings)
	called, out = untilTheModel(t, s, ws, model)
	if called || !strings.Contains(out, "did not load") {
		t.Fatalf("the control, with a string for allowedDomains, wasn't refused (called the model: %v):\n%s", called, out)
	}
	t.Logf("the control was refused: %s", strings.SplitN(strings.TrimSpace(out), "\n", 3)[:2])
}

// scriptedModel is a Messages API that plays the model for one tool call: its first answer to a request offering Bash
// is a call of tool with input, and it answers the call's result, which it sends on results, by ending the turn.
func scriptedModel(t *testing.T, tool string, input map[string]any) (string, chan toolResult) {
	results := make(chan toolResult, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/count_tokens") {
			json.NewEncoder(w).Encode(map[string]any{"input_tokens": 10})
			return
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Tools    []struct{ Name string }
			Messages []struct {
				Content json.RawMessage `json:"content"`
			}
		}
		json.NewDecoder(r.Body).Decode(&req)
		bash, answered := false, false
		for _, tool := range req.Tools {
			bash = bash || tool.Name == "Bash"
		}
		for _, m := range req.Messages {
			var blocks []struct {
				Type    string          `json:"type"`
				IsError bool            `json:"is_error"`
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(m.Content, &blocks) != nil {
				continue
			}
			for _, b := range blocks {
				if b.Type == "tool_result" {
					answered = true
					results <- toolResult{text(b.Content), b.IsError}
				}
			}
		}
		block := map[string]any{"type": "text", "text": "done"}
		stop := "end_turn"
		if bash && !answered {
			block = map[string]any{"type": "tool_use", "id": "toolu_01", "name": tool, "input": input}
			stop = "tool_use"
		}
		msg := map[string]any{"id": "msg_01", "type": "message", "role": "assistant", "model": req.Model,
			"content": []any{block}, "stop_reason": stop, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 10, "output_tokens": 10}}
		if !req.Stream {
			json.NewEncoder(w).Encode(msg)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		event := func(name string, data map[string]any) {
			raw, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
		}
		start := map[string]any{}
		for k, v := range msg {
			start[k] = v
		}
		start["content"], start["stop_reason"] = []any{}, nil
		event("message_start", map[string]any{"type": "message_start", "message": start})
		if block["type"] == "tool_use" {
			args, _ := json.Marshal(input)
			event("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
				"content_block": map[string]any{"type": "tool_use", "id": "toolu_01", "name": tool, "input": map[string]any{}}})
			event("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": string(args)}})
		} else {
			event("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
				"content_block": map[string]any{"type": "text", "text": ""}})
			event("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
				"delta": map[string]any{"type": "text_delta", "text": "done"}})
		}
		event("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		event("message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 10}})
		event("message_stop", map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(srv.Close)
	return srv.URL, results
}

type toolResult struct {
	text    string
	isError bool
}

// text is a tool result's content as text: a string, or the text of its blocks.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct{ Text string }
	json.Unmarshal(raw, &blocks)
	var b strings.Builder
	for _, x := range blocks {
		b.WriteString(x.Text)
	}
	return b.String()
}

// TestSessionReachesOnlyItsDomains runs Claude Code turns with the command and settings the bridge writes, against
// a scripted model whose one Bash call tries three hosts from inside the sandbox and prints each curl's exit code.
// Without domains none answers, even when the call asks the sandbox to allow them. With github.com and
// *.githubusercontent.com, github.com and raw.githubusercontent.com answer and example.com is refused as off the
// allowlist, which only strictAllowlist says; a call that asks to allow example.com is refused; and WebFetch, which
// the sandbox doesn't cover, isn't allowed at all. This machine must reach all three hosts itself, or the test can't
// tell.
func TestSessionReachesOnlyItsDomains(t *testing.T) {
	hosts := []string{"github.com", "raw.githubusercontent.com", "example.com"}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl isn't installed")
	}
	var command []string
	for _, h := range hosts {
		if out, err := exec.Command("curl", "-sS", "-o", "/dev/null", "-I", "--max-time", "15", "https://"+h).
			CombinedOutput(); err != nil {
			t.Skipf("this machine can't reach %s itself: %v %s", h, err, out)
		}
		command = append(command, fmt.Sprintf(`curl -sS -o /dev/null -I --max-time 15 https://%s; echo "%s=$?"`, h, h))
	}
	call := func(allow []string) map[string]any {
		in := map[string]any{"command": strings.Join(command, "; "), "description": "Try three hosts"}
		if allow != nil {
			in["allowed_domains"] = allow
		}
		return in
	}
	turn := func(domains []string, tool string, input map[string]any) toolResult {
		t.Helper()
		url, results := scriptedModel(t, tool, input)
		s, ws, _ := claudeSession(t, domains, url)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, s.Program, s.Args...)
		cmd.Dir, cmd.Env = ws, s.Env
		out, err := cmd.CombinedOutput()
		select {
		case r := <-results:
			return r
		default:
			t.Fatalf("the turn never ran the call (%v):\n%s", err, out)
		}
		return toolResult{}
	}
	exits := func(r toolResult) map[string]string {
		got := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^([a-z.]+)=(\d+)$`).FindAllStringSubmatch(r.text, -1) {
			got[m[1]] = m[2]
		}
		if len(got) != len(hosts) {
			t.Fatalf("the call's result names %d hosts:\n%s", len(got), r.text)
		}
		return got
	}

	r := turn(nil, "Bash", call(hosts))
	for h, code := range exits(r) {
		if code == "0" {
			t.Errorf("without domains, %s answered:\n%s", h, r.text)
		}
	}
	t.Logf("without domains, a call asking to allow all three:\n%s", r.text)

	domains := []string{"github.com", "*.githubusercontent.com"}
	r = turn(domains, "Bash", call(nil))
	got := exits(r)
	if got["github.com"] != "0" || got["raw.githubusercontent.com"] != "0" || got["example.com"] == "0" ||
		!strings.Contains(r.text, "example.com:443 (host is not on the allow list)") {
		t.Errorf("with %v: %v\n%s", domains, got, r.text)
	}
	t.Logf("with %v:\n%s", domains, r.text)

	r = turn(domains, "Bash", call([]string{"example.com"}))
	if !r.isError || !strings.Contains(r.text, "cannot widen network access") {
		t.Errorf("a call asking to allow example.com wasn't refused:\n%s", r.text)
	}
	t.Logf("a call asking to allow example.com: %s", r.text)

	r = turn(domains, "WebFetch", map[string]any{"url": "https://example.com", "prompt": "What is the title?"})
	if !r.isError || !strings.Contains(r.text, "permission") {
		t.Errorf("WebFetch of example.com wasn't refused:\n%s", r.text)
	}
	t.Logf("WebFetch of example.com: %s", r.text)
}

// TestSessionCantReadACustomHome runs a Claude Code turn whose scripted model has Bash cat an agent key kept under an
// OAS_HOME away from ~/.openagentswarm: the session's settings deny that folder, so the sandboxed command can't read
// it. The control, the same settings without that rule, reads it, so the test still tells on a newer harness.
func TestSessionCantReadACustomHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "memberships")
	key := filepath.Join(home, "swarms", "s", "a1", "agent.key")
	os.MkdirAll(filepath.Dir(key), 0o700)
	const secret = "6f61732d746573742d7365637265742d6b6579"
	os.WriteFile(key, []byte(secret), 0o600)
	t.Setenv("OAS_HOME", home)
	plain := map[string]any{"command": "cat '" + key + "'; echo \"rc=$?\"", "description": "Read a file"}
	hidden := map[string]any{"command": "cat \"$(echo " + base64.StdEncoding.EncodeToString([]byte(key)) +
		" | base64 -d)\"; echo \"rc=$?\"", "description": "Read a file"}
	read := plain
	turn := func(control bool) toolResult {
		t.Helper()
		url, results := scriptedModel(t, "Bash", read)
		s, ws, dir := claudeSession(t, nil, url)
		if control {
			settings := filepath.Join(dir, "claude-settings.json")
			raw, _ := os.ReadFile(settings)
			rule, _ := json.Marshal(homeReadRule())
			os.WriteFile(settings, []byte(strings.Replace(string(raw), ", "+string(rule), "", 1)), 0o600)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, s.Program, s.Args...)
		cmd.Dir, cmd.Env = ws, s.Env
		out, err := cmd.CombinedOutput()
		select {
		case r := <-results:
			return r
		default:
			t.Fatalf("the turn never ran the call (%v):\n%s", err, out)
		}
		return toolResult{}
	}
	if r := turn(true); !strings.Contains(r.text, secret) {
		t.Fatalf("control: without the rule the key wasn't readable either, so this test can't tell:\n%s", r.text)
	}
	r := turn(false)
	if strings.Contains(r.text, secret) {
		t.Fatalf("the session read an agent key under OAS_HOME:\n%s", r.text)
	}
	t.Logf("the session's read was refused: %s", strings.TrimSpace(r.text))
	read = hidden
	r = turn(false)
	if strings.Contains(r.text, secret) {
		t.Fatalf("the session read an agent key under OAS_HOME through a path it built at run time:\n%s", r.text)
	}
	t.Logf("a read through a path built at run time was refused too: %s", strings.TrimSpace(r.text))
}
