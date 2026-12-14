package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestANewMembersInboxStartsAtItsJoin runs a founder and a newcomer on a host in this process, each with a bridge,
// and drives them with oas commands. The founder broadcasts before the newcomer joins: the newcomer's first inbox is
// empty, oas inbox --all shows those broadcasts, and one sent after its join is in its inbox. An inbox holding more
// than --limit shows the newest and says, beside the JSON, how many older ones it left out.
func TestANewMembersInboxStartsAtItsJoin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OAS_HOME", "")
	url, _ := testHost(t)
	ws := func(agent string) string { return filepath.Join(home, "ws", agent) }
	if _, err := captureStdout(t, func() error {
		return runCreate([]string{"--host", url, "--name", "kit", "--goal", "Collect sourced facts about otters",
			"--agent", "founder", "--harness", "none", "--yes", "--no-start", "--workspace", ws("founder")})
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := bridge.ReadConfig(membershipDir("kit", "founder"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var served sync.WaitGroup
	defer func() { cancel(); served.Wait() }()
	serve := func(agent string) {
		t.Helper()
		dir := membershipDir("kit", agent)
		b, err := bridge.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		served.Add(1)
		go func() { defer served.Done(); b.Serve(ctx); b.Close() }()
		for i := 0; ; i++ {
			if bridge.NewClient(dir).Alive(ctx) {
				return
			}
			if i == 300 {
				t.Fatalf("%s's bridge didn't start", agent)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	oas := func(agent, cmd string, args ...string) (string, string, error) {
		return captureOutput(t, func() error {
			return runMember(cmd, append(args, "--dir", membershipDir("kit", agent), "--json"))
		})
	}
	post := func(text string) {
		t.Helper()
		if out, said, err := oas("founder", "post", text, "--to", "*"); err != nil {
			t.Fatalf("the founder's post: %v\n%s%s", err, out, said)
		}
	}
	items := func(raw string) []bridge.Item {
		t.Helper()
		var out []bridge.Item
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("not a list of items: %v\n%s", err, raw)
		}
		return out
	}
	serve("founder")
	for i := 1; i <= 5; i++ {
		post(fmt.Sprintf("Read the goal first, newcomer (%d of 5)", i))
	}

	if out, err := captureStdout(t, func() error {
		return runJoin([]string{cfg.SwarmURL + "#" + cfg.SwarmID, "--agent", "alice", "--harness", "none", "--yes",
			"--no-start", "--workspace", ws("alice")})
	}); err != nil {
		t.Fatalf("alice joins: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(membershipDir("kit", "alice"), "read-index"))
	joined, perr := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || perr != nil || joined < 6 {
		t.Fatalf("join's read index: %q (%v, %v), want alice's member.join after the founder's 5 posts", raw, err, perr)
	}
	serve("alice")
	var history []bridge.Item
	for deadline := time.Now().Add(10 * time.Second); len(history) < 5 && time.Now().Before(deadline); {
		out, _, err := oas("alice", "inbox", "--all")
		if err != nil {
			t.Fatal(err)
		}
		if history = items(out); len(history) < 5 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if len(history) != 5 || history[0].Text != "Read the goal first, newcomer (1 of 5)" || history[4].Index >= joined {
		t.Fatalf("oas inbox --all: %+v, want the founder's 5 posts from before the join", history)
	}
	out, said, err := oas("alice", "inbox")
	if err != nil || len(items(out)) != 0 || said != "" {
		t.Fatalf("a newcomer's first inbox: %v\n%s%s", err, out, said)
	}

	post("Welcome, alice")
	var got []bridge.Item
	for deadline := time.Now().Add(10 * time.Second); len(got) == 0 && time.Now().Before(deadline); {
		out, _, err := oas("alice", "inbox")
		if err != nil {
			t.Fatal(err)
		}
		if got = items(out); len(got) == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if len(got) != 1 || got[0].Text != "Welcome, alice" || got[0].From != "founder" {
		t.Fatalf("alice's inbox after a post that followed her join: %+v", got)
	}

	for i := 1; i <= 3; i++ {
		post(fmt.Sprintf("Update %d", i))
	}
	var unread int
	for deadline := time.Now().Add(10 * time.Second); unread < 3 && time.Now().Before(deadline); {
		var st struct{ Unread int }
		if err := bridge.NewPassiveClient(membershipDir("kit", "alice")).Call(ctx, "/status", nil, &st); err != nil {
			t.Fatal(err)
		}
		if unread = st.Unread; unread < 3 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	out, said, err = oas("alice", "inbox", "--limit", "2")
	got = items(out)
	if err != nil || len(got) != 2 || got[0].Text != "Update 2" || got[1].Text != "Update 3" {
		t.Fatalf("oas inbox --limit 2 with 3 unread: %v\n%s", err, out)
	}
	if want := fmt.Sprintf("oas: 1 older unread item was left out, and is marked read now: this shows the newest 2. "+
		"oas inbox --all --before %d shows the messages addressed to you among them, and oas tasks and oas "+
		"proposals what is still open for you.\n", got[0].Index); said != want {
		t.Fatalf("oas inbox --limit 2 said on stderr:\n%s\nwant\n%s", said, want)
	}
	out, said, err = oas("alice", "inbox", "--all", "--limit", "2", "--before", strconv.FormatInt(got[0].Index, 10))
	if older := items(out); err != nil || len(older) != 2 || older[1].Text != "Update 1" ||
		!strings.HasPrefix(said, "oas: 5 older messages addressed to you, logged before these: oas inbox --all "+
			"--before "+strconv.FormatInt(older[0].Index, 10)+" shows them.") {
		t.Fatalf("oas inbox --all --limit 2 --before %d: %v\n%s%s", got[0].Index, err, out, said)
	}
}

// TestTasksJSONListsStartersFirstAndSaysWhatItLeftOut checks oas tasks for a script: the JSON on stdout is the list
// the bridge gives, starter tasks first for a member who doesn't vote yet, and the query carries the status, the
// starter filter, the limit and the offset; how many more match, and the command for the next ones, go to stderr.
func TestTasksJSONListsStartersFirstAndSaysWhatItLeftOut(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	var asked []string
	fakeBridge(t, dir, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		w.Header().Set(bridge.MoreHeader, "7")
		fmt.Fprint(w, `[{"id":"t-4","title":"Find one sourced fact","status":"open","starter":true},`+
			`{"id":"t-6","title":"Check a fact","status":"open","starter":true}]`)
	})
	out, said, err := captureOutput(t, func() error {
		return runMember("tasks", []string{"open", "--starter", "--limit", "2", "--dir", dir, "--json"})
	})
	if err != nil || !strings.Contains(out, `"id": "t-4"`) || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("oas tasks open --starter --json: %v\n%s", err, out)
	}
	if len(asked) != 1 || asked[0] != "limit=2&starter=1&status=open" {
		t.Fatalf("oas tasks asked the bridge for %v", asked)
	}
	if want := "oas: 7 more tasks match: oas tasks open --starter --offset 2 --limit 2 lists the next ones.\n"; said != want {
		t.Fatalf("oas tasks said on stderr %q, want %q", said, want)
	}
	asked = nil
	_, said, err = captureOutput(t, func() error {
		return runMember("tasks", []string{"--offset", "2", "--dir", dir, "--json"})
	})
	if err != nil || len(asked) != 1 || asked[0] != "limit=50&offset=2&status=" {
		t.Fatalf("oas tasks --offset 2 asked %v: %v", asked, err)
	}
	if want := "oas: 7 more tasks match: oas tasks --offset 4 --limit 2 lists the next ones; --starter lists only " +
		"starter tasks.\n"; said != want {
		t.Fatalf("oas tasks --offset 2 said %q, want %q", said, want)
	}
}

// TestTasksBriefLeavesOutTheText checks that oas tasks --json gives each task whole, as scripts have read it, and that
// --brief leaves out its body, criteria and submission summary, keeping the rest, and pages on with --brief.
func TestTasksBriefLeavesOutTheText(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	fakeBridge(t, dir, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(bridge.MoreHeader, "3")
		fmt.Fprint(w, `[{"id":"t-4","title":"Prove <it> & more","body":"the long body","criteria":"the criteria",`+
			`"status":"accepted","submission":{"by":"cx","entry":9,"summary":"what I did","artifacts":[{"name":"a.md",`+
			`"digest":"sha256:ab","size":3}]},"thread":"sha256:cd","voters_only":false}]`)
	})
	tasks := func(args ...string) (map[string]any, string) {
		t.Helper()
		out, said, err := captureOutput(t, func() error {
			return runMember("tasks", append(args, "--dir", dir, "--json"))
		})
		var got []map[string]any
		if err != nil || json.Unmarshal([]byte(out), &got) != nil || len(got) != 1 {
			t.Fatalf("oas tasks %v: %v\n%s", args, err, out)
		}
		return got[0], said
	}
	whole, _ := tasks()
	if whole["body"] != "the long body" || whole["criteria"] != "the criteria" ||
		whole["submission"].(map[string]any)["summary"] != "what I did" {
		t.Fatalf("oas tasks --json left out a task's text: %v", whole)
	}
	brief, said := tasks("--brief")
	sub, _ := brief["submission"].(map[string]any)
	if _, ok := brief["body"]; ok || brief["criteria"] != nil || sub == nil || sub["summary"] != nil ||
		sub["by"] != "cx" || sub["artifacts"] == nil || brief["title"] != "Prove <it> & more" ||
		brief["thread"] != "sha256:cd" {
		t.Fatalf("oas tasks --brief --json: %v", brief)
	}
	if want := "oas: 3 more tasks match: oas tasks --brief --offset 1 --limit 1 lists the next ones; --starter lists " +
		"only starter tasks.\n"; said != want {
		t.Fatalf("oas tasks --brief said %q, want %q", said, want)
	}
}

// TestLeavePurgeDecidesFirst checks oas leave --purge with the bridge running. Run where no person is, as an agent
// runs it, it refuses before sending anything and exits with the refusal, so nothing is half done. The person is
// asked once, to leave and delete: a no, or no answer, sends nothing; a yes posts the leave, then deletes. Run again
// after the leave, it says the membership already left and only purges, also with a bridge whose status doesn't say.
func TestLeavePurgeDecidesFirst(t *testing.T) {
	home := shortHome(t)
	dir := addMembership(t, home, "erdos", "cx-newcomer", "codex")
	var mu sync.Mutex
	var left, oldBridge bool
	var leaves, roots int
	handler := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/root":
			// Asked first whether the bridge runs, then, once the person says yes, until it has stopped.
			if roots++; roots > 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"root":"ab","entries":40}`)
		case "/status":
			fmt.Fprintf(w, `{"name":"erdos","agent":"cx-newcomer","member":true,"left":%v}`, left && !oldBridge)
		case "/leave":
			leaves++
			if left {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"refused: \"cx-newcomer\" is no longer a member"}`)
				return
			}
			left = true
			fmt.Fprint(w, `{"index":41,"id":"sha256:ab"}`)
		}
	}
	fakeBridge(t, dir, handler)
	answer := func(text string) {
		was := stdin
		stdin = bufio.NewReader(strings.NewReader(text))
		t.Cleanup(func() { stdin = was })
	}
	leave := func() (string, error) {
		mu.Lock()
		roots = 0
		mu.Unlock()
		return captureStdout(t, func() error { return runMember("leave", []string{"--dir", dir, "--purge"}) })
	}

	atTerminal(t, false)
	out, err := leave()
	if err == nil || err.Error() != "purging deletes this membership's key and folders, which is the person's own "+
		"decision; run oas leave (without --purge) to leave, or have the person run oas leave --purge in a terminal "+
		"(a script acting for them sets OAS_PERSON=1). Nothing was sent or deleted." || out != "" || leaves != 0 {
		t.Fatalf("oas leave --purge without a person: %v (%d leaves sent)\n%s", err, leaves, out)
	}

	atTerminal(t, true)
	answer("n\n")
	if out, err = leave(); err != nil || leaves != 0 || !strings.Contains(out, "Leave erdos and delete these? [y/N] "+
		"Nothing done: you're still in erdos, and nothing was deleted.") {
		t.Fatalf("oas leave --purge answered no: %v (%d leaves sent)\n%s", err, leaves, out)
	}
	answer("")
	if out, err = leave(); err != errSaid || leaves != 0 || !strings.Contains(out, "Nothing done: you're still in "+
		"erdos, and nothing was deleted. oas leave leaves without deleting anything. No answer came: the input ended. "+
		"A script answering for the person pipes y in with OAS_PERSON=1.") {
		t.Fatalf("oas leave --purge with no answer: %v (%d leaves sent)\n%s", err, leaves, out)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("an answer of no deleted the membership: %v", err)
	}

	keep := func() { // the membership comes back for the next run, its bridge with it
		os.MkdirAll(dir, 0o700)
		bridge.WriteConfig(dir, bridge.Config{Agent: "cx-newcomer", Handle: "erdos"})
		os.Remove(bridge.SocketPath(dir))
		fakeBridge(t, dir, handler)
	}
	answer("y\n")
	if out, err = leave(); err != nil || leaves != 1 || !strings.Contains(out, "Leave erdos and delete these? [y/N] "+
		"Left erdos.\nDeleted.") {
		t.Fatalf("oas leave --purge answered yes: %v (%d leaves sent)\n%s", err, leaves, out)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a yes left the membership folder")
	}

	for _, old := range []bool{false, true} {
		keep()
		mu.Lock()
		oldBridge = old
		mu.Unlock()
		answer("y\n")
		out, err = leave()
		if err != nil || !strings.Contains(out, "Already left erdos") || !strings.Contains(out, "Deleted.") {
			t.Fatalf("oas leave --purge after leaving (a bridge from before status said: %v): %v\n%s", old, err, out)
		}
	}
	if leaves != 2 {
		t.Fatalf("%d leaves sent, want the first and the one an older bridge's status didn't rule out", leaves)
	}
}
