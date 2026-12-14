package mcpserver

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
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
	if isErr || !strings.HasSuffix(out, "]1 more task match: call swarm_tasks again with offset 4 for the next "+
		"ones.") {
		t.Fatalf("swarm_tasks: %v\n%s", isErr, out)
	}
	if want := []string{"limit=0", "all=1&before=2400&limit=2", "limit=0&offset=3&starter=1&status=open"}; strings.Join(
		asked, " ") != strings.Join(want, " ") {
		t.Fatalf("the tools asked the bridge for %q, want %q", asked, want)
	}
}
