package mcpserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestClaimAsksAfterAGoalChange runs swarm_claim after a goal change the person hasn't acknowledged: the person is
// asked, a yes acknowledges that goal version and claims, and anything else claims nothing. Its first-vote half checks
// that the person's answer to their first vote goes to the bridge marked as theirs.
func TestClaimAsksAfterAGoalChange(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	pending := 3
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"goal": "Map every tide pool", "goal_pending": pending})
	})
	mux.HandleFunc("POST /goal-ack", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, "ack", strings.TrimSpace(string(must(json.Marshal(in["version"])))))
		pending = 0
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("POST /claim", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "claim")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("GET /proposals", func(w http.ResponseWriter, r *http.Request) {
		// A removal, which the agent votes on alone once the person has voted: this first vote is theirs only as their
		// first.
		w.Write([]byte(`[{"id":"p-1","type":"member.remove","value":"bob","status":"open","thread":"sha256:aa"}]`))
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) })
	mux.HandleFunc("POST /vote", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, "vote "+in["choice"].(string)+" "+string(must(json.Marshal(in["person"]))))
		w.Write([]byte(`{"ok":true}`))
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
	var asked []string
	answer := &mcp.ElicitResult{Action: "accept", Content: map[string]any{"keep_working": false}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{
		ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked = append(asked, req.Params.Message)
			return answer, nil
		}}).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	if out, isErr := callTool(t, cs, "swarm_claim", map[string]any{"task": "t-1"}); !isErr || len(calls) != 0 ||
		!strings.Contains(out, "didn't acknowledge") {
		t.Fatalf("the person said no: %v %s %v", isErr, out, calls)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "Map every tide pool") {
		t.Fatalf("what the person was asked: %v", asked)
	}
	answer = &mcp.ElicitResult{Action: "accept", Content: map[string]any{"keep_working": true}}
	if out, isErr := callTool(t, cs, "swarm_claim", map[string]any{"task": "t-1"}); isErr ||
		strings.Join(calls, " ") != "ack 3 claim" {
		t.Fatalf("the person said yes: %v %s %v", isErr, out, calls)
	}
	calls = nil
	if _, isErr := callTool(t, cs, "swarm_claim", map[string]any{"task": "t-2"}); isErr || len(asked) != 2 ||
		strings.Join(calls, " ") != "claim" {
		t.Fatalf("once acknowledged, a claim asks nothing: %v %v %v", isErr, asked, calls)
	}

	// The first vote: the person's answer is sent as theirs.
	calls = nil
	answer = &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "no"}}
	callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-1"})
	callTool(t, cs, "swarm_vote", map[string]any{"proposal": "p-1", "choice": "yes", "reason": "fine"})
	if len(asked) != 3 || !strings.Contains(asked[2], "first vote") || strings.Join(calls, " ") != "vote no true" {
		t.Fatalf("the first vote: %v %v", asked, calls)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// TestAnswersHoldWhileQuestionsAreOpen checks the two races a question left open can meet: the person's answer is
// the vote even if the vote's mode changed meanwhile, and acknowledging a goal acknowledges the version shown even
// if the goal changed again; and that a headless session asks nothing.
func TestAnswersHoldWhileQuestionsAreOpen(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	pending := 3
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"goal": "Goal " + strings.Repeat("I", pending), "goal_pending": pending})
	})
	mux.HandleFunc("POST /goal-ack", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, "ack "+string(must(json.Marshal(in["version"]))))
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("POST /claim", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":true}`)) })
	mux.HandleFunc("GET /proposals", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"p-1","type":"goal.set","value":"x","status":"open","thread":"sha256:aa"}]`))
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) })
	mux.HandleFunc("POST /vote", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, "vote "+in["choice"].(string))
		w.Write([]byte(`{"ok":true}`))
	})
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	connect := func(handler func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error)) *mcp.ClientSession {
		st, ct := mcp.NewInMemoryTransports()
		ss, err := newServer(func(context.Context) (string, error) { return dir, nil }).Connect(context.Background(), st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ss.Close() })
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{ElicitationHandler: handler}).
			Connect(context.Background(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return cs
	}
	// The person gives their agent every vote, so only the first-vote rule makes this one theirs.
	auto := map[string]string{"*": "auto"}
	asked := 0
	cs := connect(func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked++
		if strings.Contains(req.Params.Message, "changed its goal") {
			pending = 4 // the goal changes again while the question is open
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"keep_working": true}}, nil
		}
		// The person's first vote lands another way while this question is open.
		bridge.WriteConfig(dir, bridge.Config{Agent: "amber", FirstVoteDone: true, VotePolicy: auto})
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "no"}}, nil
	})
	bridge.WriteConfig(dir, bridge.Config{Agent: "amber", VotePolicy: auto})
	callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-1"})
	callTool(t, cs, "swarm_vote", map[string]any{"proposal": "p-1", "choice": "yes", "reason": "fine"})
	callTool(t, cs, "swarm_claim", map[string]any{"task": "t-1"})
	if strings.Join(calls, ", ") != "vote no, ack 3" {
		t.Fatalf("the person's answers: %v", calls)
	}

	Headless = true
	t.Cleanup(func() { Headless = false })
	calls, asked, pending = nil, 0, 5
	bridge.WriteConfig(dir, bridge.Config{Agent: "amber", VotePolicy: auto})
	cs = connect(func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked++
		return &mcp.ElicitResult{Action: "decline"}, nil
	})
	callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-1"})
	if out, isErr := callTool(t, cs, "swarm_vote", map[string]any{"proposal": "p-1", "choice": "yes", "reason": "x"}); !isErr ||
		asked != 0 || len(calls) != 0 || !strings.Contains(out, "first vote") {
		t.Fatalf("a headless session's vote that is the person's: %v %s, asked %d, sent %v", isErr, out, asked, calls)
	}
}
