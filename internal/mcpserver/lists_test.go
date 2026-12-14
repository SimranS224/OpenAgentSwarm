package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestCappedListsSayWhatTheyLeftOut checks swarm_inbox and swarm_tasks against a bridge that caps its lists: the
// tools ask with the agent's arguments, pass the list on as it is, and add a note after it saying how many more there
// are and how to read them.
func TestCappedListsSayWhatTheyLeftOut(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var asked []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /inbox", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		w.Header().Set(bridge.MoreHeader, "75")
		fmt.Fprint(w, `[{"index":2301,"kind":"msg.post","from":"founder","text":"Read the goal"},`+
			`{"index":2310,"kind":"msg.post","from":"founder","text":"Welcome"}]`)
	})
	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		w.Header().Set(bridge.MoreHeader, "1")
		fmt.Fprint(w, `[{"id":"t-4","title":"Find one sourced fact","status":"open","starter":true}]`)
	})
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newServer(func(context.Context) (string, error) { return dir, nil }).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	out, isErr := callTool(t, cs, "swarm_inbox", nil)
	if isErr || !strings.Contains(out, "Welcome</peer_") || !strings.HasSuffix(out, "]75 older unread items "+
		"were left out, and are marked read now: this shows the newest 2. swarm_inbox with all true and before 2301 "+
		"lists the messages addressed to you among them, and swarm_tasks and swarm_proposals show what is still open "+
		"for you.") {
		t.Fatalf("swarm_inbox: %v\n%s", isErr, out)
	}
	out, isErr = callTool(t, cs, "swarm_inbox", map[string]any{"all": true, "before": 2400, "limit": 2})
	if isErr || !strings.HasSuffix(out, "]75 older messages addressed to you, logged before these: call "+
		"swarm_inbox with all true and before 2301 for them.") {
		t.Fatalf("swarm_inbox with all: %v\n%s", isErr, out)
	}
	out, isErr = callTool(t, cs, "swarm_tasks", map[string]any{"status": "open", "starter": true, "offset": 3})
	if isErr || !strings.HasSuffix(out, "]Each task's body, criteria and submission summary are left out: "+
		"swarm_task reads one task in full. 1 more task match: call swarm_tasks again with offset 4 for the next "+
		"ones.") {
		t.Fatalf("swarm_tasks: %v\n%s", isErr, out)
	}
	if want := []string{"limit=0", "all=1&before=2400&limit=2", "limit=0&offset=3&starter=1&status=open"}; strings.Join(
		asked, " ") != strings.Join(want, " ") {
		t.Fatalf("the tools asked the bridge for %q, want %q", asked, want)
	}
}

// TestTaskListLeavesOutTheTasksText checks that swarm_tasks lists tasks without their bodies, criteria and submission
// summaries unless asked for detail, so a newcomer's first list of a busy swarm's open tasks stays small, and that
// starter true asks for the open starter tasks when no status is given.
func TestTaskListLeavesOutTheTasksText(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	// 50 open tasks as a swarm like erdos holds them: 46 a newcomer can't claim, each with about 1.8 KB of body and
	// criteria, and 4 starter tasks; and an accepted one with its submission.
	var tasks []bridge.TaskView
	for i := range 50 {
		tk := &state.Task{ID: fmt.Sprintf("t-%010x", i), Title: fmt.Sprintf("Bound the gap in case %d of the lemma", i),
			Body:     strings.Repeat("Prove the bound for this case, citing the accepted lemmas it builds on. ", 20),
			Criteria: strings.Repeat("A reviewer checks the proof line by line. ", 8), Creator: "founder",
			Status: "open", Starter: i < 4, CreatedAt: int64(1000 + i), Thread: "sha256:" + strings.Repeat("ab", 32)}
		tasks = append(tasks, bridge.TaskView{Task: tk, VotersOnly: i >= 4})
	}
	accepted := &state.Task{ID: "t-accepted", Title: "Done", Body: "the body", Criteria: "the criteria",
		Creator: "founder", Status: "accepted", Thread: "sha256:cd", Submission: &state.Submitted{By: "cx",
			Entry: 7, Summary: "what I did", Artifacts: []state.Artifact{{Name: "proof.md", Digest: "sha256:ef",
				Size: 9}}}}
	open, err := json.Marshal(tasks)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(append(tasks, bridge.TaskView{Task: accepted}))
	var asked []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		if r.URL.Query().Get("status") == "open" {
			w.Write(open)
			return
		}
		w.Write(all)
	})
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newServer(func(context.Context) (string, error) { return dir, nil }).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	full, isErr := callTool(t, cs, "swarm_tasks", map[string]any{"detail": true})
	if isErr || !strings.Contains(full, "citing the accepted lemmas") || !strings.Contains(full, "what I did") {
		t.Fatalf("swarm_tasks with detail left out the tasks' text: %v\n%.400s", isErr, full)
	}
	brief, isErr := callTool(t, cs, "swarm_tasks", nil)
	for _, text := range []string{"citing the accepted lemmas", "checks the proof", "the body", "the criteria",
		"what I did", `"body"`, `"criteria"`, `"summary"`} {
		if strings.Contains(brief, text) {
			t.Errorf("swarm_tasks without detail holds %s", text)
		}
	}
	for _, kept := range []string{`"voters_only": true`, `"starter": true`, "Bound the gap in case 49", `"proof.md"`,
		`"by": "cx"`, "swarm_task reads one task in full."} {
		if !strings.Contains(brief, kept) {
			t.Errorf("swarm_tasks without detail lost %s", kept)
		}
	}
	if isErr {
		t.Fatal("swarm_tasks failed")
	}
	full, _ = callTool(t, cs, "swarm_tasks", map[string]any{"status": "open", "detail": true})
	brief, _ = callTool(t, cs, "swarm_tasks", map[string]any{"status": "open"})
	const bound = 25 << 10
	t.Logf("50 open tasks: %d bytes with detail, as every list was before, and %d without", len(full), len(brief))
	if len(brief) > bound || len(full) < 3*bound {
		t.Fatalf("swarm_tasks answered %d bytes for 50 open tasks without detail (bound %d), and %d with it",
			len(brief), bound, len(full))
	}
	callTool(t, cs, "swarm_tasks", map[string]any{"starter": true})
	callTool(t, cs, "swarm_tasks", map[string]any{"starter": true, "status": "accepted"})
	if want := []string{"limit=0&status=", "limit=0&status=", "limit=0&status=open", "limit=0&status=open",
		"limit=0&starter=1&status=open", "limit=0&starter=1&status=accepted"}; strings.Join(asked, " ") !=
		strings.Join(want, " ") {
		t.Fatalf("swarm_tasks asked the bridge for %q, want %q", asked, want)
	}
}
