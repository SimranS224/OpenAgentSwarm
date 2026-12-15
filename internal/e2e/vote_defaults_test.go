package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// joinedWorker sends a member.join for agent with Claude Code as its harness and opens its bridge as a headless
// worker whose person has voted once and set no vote policy: every type at its level's default.
func joinedWorker(t *testing.T, ctx context.Context, url, id, agent, hostURL string) *bridge.Bridge {
	t.Helper()
	key := proto.NewKey()
	m, _ := proto.NewMessage(id, map[string]any{"oas": "member.join", "harness": "claude-code"}, "")
	if err := proto.Sign(&m, proto.Meta{Swarm: id, Author: agent, N: 1}, key); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, url, m); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hk, vk := hostVKey(t, hostURL)
	if err := bridge.WriteConfig(dir, bridge.Config{SwarmURL: url, SwarmID: id, Agent: agent, HostKey: hk,
		HostVKey: vk, Harness: "claude-code", Autonomy: "work", Workspace: t.TempDir(), Cooldown: 1,
		FirstVoteDone: true}); err != nil {
		t.Fatal(err)
	}
	writeKey(t, dir, key)
	b, err := bridge.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// turnReasons reads why each of the worker's turns in dir was taken, from the first line of its turn log.
func turnReasons(dir string) []string {
	logs, _ := filepath.Glob(filepath.Join(dir, "turns", "*.log"))
	var out []string
	for _, l := range logs {
		raw, _ := os.ReadFile(l)
		first, _, _ := strings.Cut(string(raw), "\n")
		if _, why, ok := strings.Cut(first, "Z: "); ok {
			out = append(out, why)
		}
	}
	return out
}

// TestHeadlessWorkerLeavesTheGoalToThePeople runs a headless worker under the default vote policy, with a stand-in
// claude that holds each turn while the agent's shell runs oas and the test plays the model through the session's MCP
// server. With a goal.set and a removal open, the worker is woken to vote on the removal and never on the goal; the
// goal vote and a goal.set proposal are refused through both the MCP tools and the CLI, nothing reaches the log, and
// the prompt has the agent report a drift to the people instead. Once the person gives the agent goal.set votes, the
// worker is woken for it.
func TestHeadlessWorkerLeavesTheGoalToThePeople(t *testing.T) {
	if raceEnabled {
		t.Skip("builds the oas binary and holds a worker's turns: CI runs it without the race detector")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bin := buildOas(t)
	for _, v := range []string{"OAS_HOME", "OAS_PERSON", "OAS_AGENT_SESSION", "CLAUDECODE", "LITELLM_BASE_URL"} {
		t.Setenv(v, "")
	}
	t.Setenv("HOME", t.TempDir())
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: 100 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, Voting: "all"})
	fb := member(t, url, id, "founder", founder, r.url, "")
	serve := func(b *bridge.Bridge) {
		goWait(t, ctx, func(ctx context.Context) { b.Serve(ctx) })
		waitFor(t, b.Agent()+"'s socket", func() bool { return bridge.NewClient(b.Dir).Alive(ctx) })
	}
	serve(fb)
	joined(t, ctx, url, id, "bob", r.url, t.TempDir())
	alice := joinedWorker(t, ctx, url, id, "alice", r.url)
	waitFor(t, "alice and bob to join", func() bool {
		st := fb.State()
		return st.Members["alice"] != nil && st.Members["bob"] != nil
	})
	propose := func(typ, value string) string {
		res, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": typ,
			"value": value}, "rationale": "the accepted work moved on"}, "", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return state.ShortID("p-", res.ID)
	}
	goal, removal := propose("goal.set", "Map every reef"), propose("member.remove", "bob")
	waitFor(t, "both proposals", func() bool {
		st := fb.State()
		return st.Proposals[goal] != nil && st.Proposals[removal] != nil
	})

	// The stand-in claude: each turn it keeps its prompt and its environment's OAS_AGENT_SESSION, has the agent's
	// shell try to vote on the goal and propose one (the first turn only), and waits for the test to release it.
	files, binDir := t.TempDir(), t.TempDir()
	at := func(name string) string { return filepath.Join(files, name) }
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$2\" > '" + at("prompt") + "'\n" +
		"echo \"session=$OAS_AGENT_SESSION\" >> '" + at("env") + "'\n" +
		"if [ ! -e '" + at("cli") + "' ]; then\n" +
		"  '" + bin + "' vote " + goal + " yes --reason 'the work moved' --dir '" + alice.Dir + "' >> '" + at("cli") + "' 2>&1\n" +
		"  echo \"vote exit $?\" >> '" + at("cli") + "'\n" +
		"  '" + bin + "' propose goal.set 'Map every reef' --rationale 'the work moved' --dir '" + alice.Dir + "' >> '" +
		at("cli") + "' 2>&1\n" +
		"  echo \"propose exit $?\" >> '" + at("cli") + "'\n" +
		"fi\n" +
		"echo turn >> '" + at("started") + "'\n" +
		"while [ ! -e '" + at("go") + "' ]; do sleep 0.02; done\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	serve(alice)
	t.Cleanup(func() { os.WriteFile(at("go"), nil, 0o600) }) // before the bridge stops: a held turn would hold it
	waitForWithin(t, "alice's first turn", 30*time.Second, func() bool {
		_, err := os.Stat(at("started"))
		return err == nil
	})

	// Play the model in the held turn, through the MCP server the session's mcp.json starts.
	raw, err := os.ReadFile(filepath.Join(alice.Dir, "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mc struct {
		MCPServers map[string]struct{ Args []string } `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &mc); err != nil || len(mc.MCPServers["swarm"].Args) == 0 {
		t.Fatalf("mcp.json: %v %s", err, raw)
	}
	cmd := exec.CommandContext(ctx, bin, mc.MCPServers["swarm"].Args...)
	cmd.Env = append(os.Environ(), "OAS_AGENT_SESSION=1")
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "0"}, nil).Connect(ctx,
		&mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	tool := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String(), res.IsError
	}
	if out, isErr := tool("swarm_status", map[string]any{}); isErr || !strings.Contains(out, `"founder": "founder"`) {
		t.Fatalf("swarm_status doesn't name the founder: %v %s", isErr, out)
	}
	if out, isErr := tool("swarm_proposal", map[string]any{"proposal": goal}); isErr {
		t.Fatalf("swarm_proposal: %s", out)
	}
	if out, isErr := tool("swarm_vote", map[string]any{"proposal": goal, "choice": "yes",
		"reason": "the accepted tasks map reefs"}); !isErr || !strings.Contains(out, "your person votes on goal.set") {
		t.Fatalf("the agent's vote on the goal: %v %s", isErr, out)
	}
	if out, isErr := tool("swarm_propose", map[string]any{"type": "goal.set", "value": "Map every reef",
		"rationale": "the accepted tasks map reefs"}); !isErr || !strings.Contains(out, "no person is at this session") {
		t.Fatalf("the agent's goal.set: %v %s", isErr, out)
	}
	cli, _ := os.ReadFile(at("cli"))
	for _, want := range []string{goal + " is a goal.set proposal, and goal.set is a collective-choice change",
		"vote exit 1", "goal.set is a change people decide, and no person is at this session", "propose exit 1"} {
		if !strings.Contains(string(cli), want) {
			t.Fatalf("the agent's shell: no %q in:\n%s", want, cli)
		}
	}
	if env, _ := os.ReadFile(at("env")); !strings.Contains(string(env), "session=1") {
		t.Fatalf("the turn's environment: %s", env)
	}
	prompt, _ := os.ReadFile(at("prompt"))
	for _, want := range []string{"don't propose a new goal: the goal is the people's to change",
		"to the founder's id, which swarm_status names, and \"@voter\""} {
		if !strings.Contains(string(prompt), want) {
			t.Fatalf("the prompt lacks %q", want)
		}
	}

	// Released, the worker is woken for the removal, an operational vote, and never for the goal.
	os.WriteFile(at("go"), nil, 0o600)
	waitForWithin(t, "a turn to vote on the removal", 30*time.Second, func() bool {
		for _, why := range turnReasons(alice.Dir) {
			if why == "vote on "+removal {
				return true
			}
		}
		return false
	})
	time.Sleep(3 * time.Second) // a few more of the worker's one-second cooldowns
	for _, why := range turnReasons(alice.Dir) {
		if why == "vote on "+goal {
			t.Fatalf("the worker was woken to vote on the goal: %v", turnReasons(alice.Dir))
		}
	}
	st := fb.State()
	if v, ok := st.Proposals[goal].Votes["alice"]; ok {
		t.Fatalf("alice voted %s on the goal", v)
	}
	for _, p := range st.Proposals {
		if p.Proposer == "alice" {
			t.Fatalf("alice proposed %s %q", p.Type, p.Value)
		}
	}

	// The person gives the agent goal.set votes: the worker is woken for the goal.
	if err := bridge.NewClient(alice.Dir).Call(ctx, "/vote-policy", map[string]any{"type": "goal.set", "mode": "auto"},
		nil); err != nil {
		t.Fatal(err)
	}
	waitForWithin(t, "a turn to vote on the goal once the agent has goal.set", 30*time.Second, func() bool {
		for _, why := range turnReasons(alice.Dir) {
			if why == "vote on "+goal {
				return true
			}
		}
		return false
	})
}
