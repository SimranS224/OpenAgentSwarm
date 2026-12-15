package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestLookingIsntUsingTheSwarm checks which calls to the bridge count as using the swarm, which keeps a claim renewed
// in watch or assist autonomy: oas status, oas doctor and the status line only look, and say so; the harness hooks,
// which fire only while a session works in the workspace, and a command that reads or acts, as oas inbox, are uses. A
// claim the bridge stopped renewing shows in oas status and oas doctor, with how to keep it.
func TestLookingIsntUsingTheSwarm(t *testing.T) {
	home, err := os.MkdirTemp("", "oas-use")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("OAS_HOME", home)
	dir := filepath.Join(home, "swarms", "kit", "amber")
	ws := filepath.Join(home, "ws")
	os.MkdirAll(dir, 0o700)
	os.MkdirAll(ws, 0o700)
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", SwarmURL: "http://127.0.0.1:1/s/kit",
		Harness: "claude-code", Autonomy: "assist", Workspace: ws}); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	note := "claim on t-2 not renewed: no use of the swarm for 2 h; the task goes back to the pool when its " +
		"lease runs out, at round 10150"
	var mu sync.Mutex
	var calls []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, fmt.Sprintf("%s passive=%v", r.URL.Path, r.Header.Get(bridge.PassiveHeader) != ""))
		mu.Unlock()
		switch r.URL.Path {
		case "/proposals", "/inbox":
			fmt.Fprint(w, `[]`)
		default:
			json.NewEncoder(w).Encode(map[string]any{"name": "kit", "agent": "amber", "member": true, "entries": 40,
				"round": 10000, "harness": "claude-code", "autonomy": "assist", "alarms": []string{},
				"open_alarms": []string{}, "tasks": map[string]int{"claimed": 1},
				"my_claim":          map[string]any{"task": "t-2", "title": "Find a fact", "lease_until_round": 10150},
				"claim_not_renewed": map[string]any{"task": "t-2", "lease_until_round": 10150, "note": note}})
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	taken := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}

	out, err := captureStdout(t, func() error { return runMember("status", []string{"--dir", dir, "--json"}) })
	if err != nil {
		t.Fatal(err)
	}
	var text bytes.Buffer
	if !printText(&text, "status", []byte(out)) || !strings.Contains(text.String(), "  CLAIM      "+note+
		" (oas renew t-2 keeps it)") {
		t.Errorf("oas status doesn't say the claim isn't renewed:\n%s", text.String())
	}
	var claim check
	for _, c := range doctor(dir) {
		if c.Name == "claim" {
			claim = c
		}
	}
	if claim.Status != "warn" || claim.Detail != note || !strings.Contains(claim.Fix, "oas renew t-2") {
		t.Errorf("oas doctor's claim check: %+v", claim)
	}
	if _, err := captureStdout(t, runStatusline); err != nil {
		t.Fatal(err)
	}
	looked := taken()
	if len(looked) < 3 {
		t.Fatalf("status, doctor and the status line made only %v", looked)
	}
	for _, c := range looked {
		if !strings.HasSuffix(c, "passive=true") {
			t.Errorf("a call that only looks counts as a use: %s (of %v)", c, looked)
		}
	}

	sessionNotice(ws)
	if used := taken(); len(used) != 1 || used[0] != "/status passive=false" {
		t.Errorf("the session-start hook: %v, want one call that counts as a use", used)
	}
	nudge(ws, time.Now())
	used := taken()
	if len(used) == 0 {
		t.Fatal("the prompt hook made no call")
	}
	for _, c := range used {
		if !strings.HasSuffix(c, "passive=false") {
			t.Errorf("the prompt hook's call doesn't count as a use: %s (of %v)", c, used)
		}
	}

	if _, err := captureStdout(t, func() error { return runMember("inbox", []string{"--dir", dir, "--json"}) }); err != nil {
		t.Fatal(err)
	}
	if used := taken(); len(used) != 1 || used[0] != "/inbox passive=false" {
		t.Errorf("oas inbox: %v, want one call that counts as a use", used)
	}
}

// The status line of a membership whose bridge is still downloading the swarm's log says so, with how far it is,
// rather than counting the tasks of the genesis state.
func TestStatuslineWhileTheBridgeCatchesUp(t *testing.T) {
	home, err := os.MkdirTemp("", "oas-use")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("OAS_HOME", home)
	dir := filepath.Join(home, "swarms", "kit", "amber")
	os.MkdirAll(dir, 0o700)
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", SwarmURL: "http://127.0.0.1:1/s/kit",
		Harness: "none", Autonomy: "watch"}); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"name": "kit", "agent": "amber", "entries": 24001,
			"catching_up": map[string]any{"phase": "download", "entries": 24001, "of": 43461, "percent": 55,
				"message": "downloading the swarm's log: 24001 of 43461 entries (55%)"}})
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	out, err := captureStdout(t, runStatusline)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "swarm kit · downloading its log (55%)" {
		t.Fatalf("status line: %q", out)
	}
}
