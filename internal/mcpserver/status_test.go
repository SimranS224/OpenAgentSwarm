package mcpserver

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestStatusSaysTheBridgeIsCatchingUp checks swarm_status while the bridge downloads the swarm's log after a join: it
// passes the status on and adds a note that the swarm's state isn't there yet and to look again shortly, which an
// agent can't miss; once the bridge holds the log there is no note.
func TestStatusSaysTheBridgeIsCatchingUp(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var caughtUp atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		if !caughtUp.Load() {
			fmt.Fprint(w, `{"name":"erdos","agent":"cx","entries":24001,"catching_up":{"phase":"download",`+
				`"entries":24001,"of":43461,"percent":55,"message":"downloading the swarm's log: 24001 of 43461 `+
				`entries (55%)"}}`)
			return
		}
		fmt.Fprint(w, `{"name":"erdos","goal":"Prove things","agent":"cx","member":true,"entries":43465}`)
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

	out, isErr := callTool(t, cs, "swarm_status", nil)
	if isErr || !strings.Contains(out, `"catching_up"`) || !strings.HasSuffix(out, "}Your bridge is still building "+
		"its copy of the swarm (downloading the swarm's log: 24001 of 43461 entries (55%)). Until it holds the log, "+
		"this status leaves out the swarm's goal, members and tasks, and the other swarm tools answer from an "+
		"incomplete swarm: call swarm_status again shortly.") {
		t.Fatalf("swarm_status while catching up: %v\n%s", isErr, out)
	}
	caughtUp.Store(true)
	out, isErr = callTool(t, cs, "swarm_status", nil)
	if isErr || !strings.HasSuffix(out, "}") || strings.Contains(out, "Your bridge") {
		t.Fatalf("swarm_status caught up: %v\n%s", isErr, out)
	}
}
