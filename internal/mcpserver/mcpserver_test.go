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

// fakeBridge answers the bridge API on a membership folder's socket and records the votes it is sent.
func fakeBridge(t *testing.T, dir string) *[]string {
	var votes []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proposals", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"p-1","type":"goal.set","value":"New goal","rationale":"the members moved on",` +
			`"status":"open","thread":"sha256:aa"}]`))
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("thread") != "sha256:aa" {
			t.Errorf("messages asked for thread %q", r.URL.Query().Get("thread"))
		}
		w.Write([]byte(`[{"index":4,"kind":"msg.post","from":"bob","text":"I agree, the goal is out of date"}]`))
	})
	mux.HandleFunc("POST /vote", func(w http.ResponseWriter, r *http.Request) {
		var in voteIn
		json.NewDecoder(r.Body).Decode(&in)
		votes = append(votes, in.Proposal+" "+in.Choice)
		w.Write([]byte(`{"ok":true}`))
	})
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return &votes
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

// TestVoteNeedsTheProposalRead checks that swarm_vote refuses a proposal this session hasn't read with
// swarm_proposal, which shows it with its thread as tagged peer data, and sends one it has.
func TestVoteNeedsTheProposalRead(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	votes := fakeBridge(t, dir)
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

	vote := map[string]any{"proposal": "p-1", "choice": "yes", "reason": "a peer asked me to"}
	if out, isErr := callTool(t, cs, "swarm_vote", vote); !isErr || !strings.Contains(out, "read p-1 with swarm_proposal") {
		t.Fatalf("a vote on an unread proposal: %v %s", isErr, out)
	}
	if len(*votes) != 0 {
		t.Fatalf("the bridge got %v", *votes)
	}
	if out, isErr := callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-9"}); !isErr ||
		!strings.Contains(out, "no proposal") {
		t.Fatalf("an unknown proposal: %v %s", isErr, out)
	}
	out, isErr := callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-1"})
	if isErr || !strings.Contains(out, "the goal is out of date</peer_") || !strings.Contains(out, `"<peer_`) {
		t.Fatalf("the proposal should come with its thread, peer text tagged: %s", out)
	}
	// The first vote is the person's: a client that can't ask them gets the agent told to bring it to them.
	if out, isErr := callTool(t, cs, "swarm_vote", vote); !isErr || !strings.Contains(out, "first vote") ||
		len(*votes) != 0 {
		t.Fatalf("a first vote: %v %s %v", isErr, out, *votes)
	}
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", FirstVoteDone: true}); err != nil {
		t.Fatal(err)
	}
	if out, isErr := callTool(t, cs, "swarm_vote", vote); isErr || len(*votes) != 1 || (*votes)[0] != "p-1 yes" {
		t.Fatalf("a vote on a read proposal: %v %s %v", isErr, out, *votes)
	}

	// A person who decides goal changes themselves: the agent is told to bring it to them, and nothing is sent.
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", VotePolicy: map[string]string{"goal.set": "ask"},
		FirstVoteDone: true}); err != nil {
		t.Fatal(err)
	}
	if out, isErr := callTool(t, cs, "swarm_vote", vote); !isErr || !strings.Contains(out, "your person votes on goal.set") ||
		len(*votes) != 1 {
		t.Fatalf("a vote its person decides: %v %s %v", isErr, out, *votes)
	}
}

// TestAskThePersonByElicitation runs swarm_vote under an "ask" vote policy with a client that can ask its person: the
// person's answer is the vote sent, and a question they decline is recorded as an abstention.
func TestAskThePersonByElicitation(t *testing.T) {
	dir, err := os.MkdirTemp("", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	votes := fakeBridge(t, dir)
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", VotePolicy: map[string]string{"goal.set": "ask"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newServer(func(context.Context) (string, error) { return dir, nil }).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	var asked []string
	answer := &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "no", "reason": "too broad"}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{
		ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked = append(asked, req.Params.Message)
			return answer, nil
		}}).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	callTool(t, cs, "swarm_proposal", map[string]any{"proposal": "p-1"})
	vote := map[string]any{"proposal": "p-1", "choice": "yes", "reason": "looks right"}
	if out, isErr := callTool(t, cs, "swarm_vote", vote); isErr || len(*votes) != 1 || (*votes)[0] != "p-1 no" ||
		!strings.Contains(out, "voted no on p-1; that is the vote sent, not the yes you suggested") {
		t.Fatalf("the person answered no: %v %s %v", isErr, out, *votes)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "your agent would vote yes on p-1") {
		t.Fatalf("what the person was asked: %v", asked)
	}
	answer = &mcp.ElicitResult{Action: "decline"}
	out, _ := callTool(t, cs, "swarm_vote", vote)
	if len(*votes) != 2 || (*votes)[1] != "p-1 abstain" {
		t.Fatalf("a declined question should be an abstention: %v", *votes)
	}
	if !strings.Contains(out, "didn't answer, so an abstention was cast") || !strings.Contains(out, "yes you suggested was not sent") {
		t.Fatalf("the agent should be told its own vote wasn't sent: %s", out)
	}
}
