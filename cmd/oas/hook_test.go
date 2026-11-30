package main

import (
	"encoding/json"
	"fmt"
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

// TestNudgeOnlyInTheWorkspaceAndOnlyWhenNew checks the prompt hook's pointer: given in the membership's workspace
// (and folders under it) but not elsewhere, counts only, once per change, and at most every NudgeEvery.
func TestNudgeOnlyInTheWorkspaceAndOnlyWhenNew(t *testing.T) {
	home, err := os.MkdirTemp("", "oas-hook")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("OAS_HOME", home)
	dir := filepath.Join(home, "swarms", "kit", "amber")
	ws := filepath.Join(home, "ws")
	os.MkdirAll(dir, 0o700)
	os.MkdirAll(filepath.Join(ws, "lib"), 0o700)
	cfg, _ := json.Marshal(bridge.Config{Agent: "amber", Workspace: ws})
	os.WriteFile(filepath.Join(dir, "config.json"), cfg, 0o600)
	var unread atomic.Int64
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"name":"kit","agent":"amber","unread":%d,"alarms":[]}`, unread.Load())
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })

	now := time.Now()
	if got := nudge(ws, now); got != "" {
		t.Fatalf("nothing unread: %q", got)
	}
	unread.Store(3)
	if got := nudge(home, now); got != "" {
		t.Fatalf("outside the workspace: %q", got)
	}
	got := nudge(filepath.Join(ws, "lib"), now)
	if !strings.Contains(got, "agent amber's workspace in the swarm \"kit\", which has 3 unread items") {
		t.Fatalf("in the workspace: %q", got)
	}
	if got := nudge(ws, now.Add(time.Minute)); got != "" {
		t.Fatalf("the same count again: %q", got)
	}
	unread.Store(4)
	if got := nudge(ws, now.Add(2*time.Minute)); got != "" {
		t.Fatalf("a new item within %s of the last pointer: %q", NudgeEvery, got)
	}
	if got := nudge(ws, now.Add(NudgeEvery+time.Minute)); !strings.Contains(got, "4 unread items") {
		t.Fatalf("a new item after %s: %q", NudgeEvery, got)
	}
	unread.Store(0)
	nudge(ws, now.Add(NudgeEvery+2*time.Minute))
	unread.Store(4)
	if got := nudge(ws, now.Add(3*NudgeEvery)); !strings.Contains(got, "4 unread items") {
		t.Fatalf("new items after the agent read the old ones, the count the same as before: %q", got)
	}
}
