package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestAChangeToTheCheckIsThePersons runs a repository's declared check through a swarm: a first step declares the
// check, a later submission edits the check script, the reviewer's bridge reports it and refuses the agent's accept
// through the socket API the MCP tools use, naming the person's flag, the person's accept goes through, and the
// submitter's bridge raises CHECKER once it rebuilds past the step.
func TestAChangeToTheCheckIsThePersons(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), "", "")
	founder := proto.NewKey()
	url, id := createSwarm(t, r, founder)
	fb := member(t, url, id, "founder", founder, r.url, "")
	alice := joined(t, ctx, url, id, "alice", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { fb.Serve(ctx) })
	goWait(t, ctx, func(ctx context.Context) { alice.Follow(ctx) })
	if _, err := fb.Send(ctx, map[string]any{"oas": "repo.create", "name": "lib"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	var tasks []string
	for i := 0; i < 2; i++ {
		res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": fmt.Sprintf("change %d", i),
			"criteria": "the check passes", "starter": true, "repo": "lib"}, "", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, state.ShortID("t-", res.ID))
	}
	write := func(dir, name, body string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
	}
	submit := func(task string, files map[string]string) {
		t.Helper()
		if _, err := alice.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
			t.Fatal(err)
		}
		waitTask(t, alice, task, "claimed")
		s := synced(t, ctx, alice, task)
		for name, body := range files {
			write(s.Dir, name, body)
		}
		if _, err := alice.SubmitCode(ctx, task, "change "+task); err != nil {
			t.Fatal(err)
		}
		waitTask(t, fb, task, "submitted")
	}

	// The first step declares the check; with no declaration at its base, it is reviewed as before.
	submit(tasks[0], map[string]string{
		bridge.CheckFile:   "command = [\"sh\", \"scripts/check.sh\"]\ntimeout = \"1m\"\nprotected = [\"scripts\"]\n",
		"scripts/check.sh": "test \"$(cat answer.txt)\" = 42\n",
		"answer.txt":       "42\n",
	})
	client := bridge.NewClient(fb.Dir)
	var rev bridge.CodeReview
	if err := client.Call(ctx, "/fetch-submission", map[string]any{"task": tasks[0]}, &rev); err != nil ||
		!rev.OK || rev.Trust != nil {
		t.Fatalf("the first step's review: %+v %v", rev, err)
	}
	if err := client.Call(ctx, "/review", map[string]any{"task": tasks[0], "decision": "accept"}, nil); err != nil {
		t.Fatal(err)
	}
	waitTask(t, alice, tasks[0], "accepted")

	// The second edits the check so that anything passes.
	submit(tasks[1], map[string]string{"scripts/check.sh": "exit 0\n", "answer.txt": "41\n"})
	if err := client.Call(ctx, "/fetch-submission", map[string]any{"task": tasks[1]}, &rev); err != nil ||
		!rev.OK || rev.Trust == nil || len(rev.Trust.Protected) != 1 ||
		rev.Trust.Protected[0] != (bridge.ProtectedChange{File: "scripts/check.sh", Change: "modified"}) {
		t.Fatalf("the change to the check's review: %+v %v", rev.Trust, err)
	}
	err := client.Call(ctx, "/review", map[string]any{"task": tasks[1], "decision": "accept",
		"note": "the check passes"}, nil)
	if err == nil || !strings.Contains(err.Error(), "oas review "+tasks[1]+" accept --accept-protected") {
		t.Fatalf("an agent's accept of a change to the check: %v", err)
	}
	if err := client.Call(ctx, "/review", map[string]any{"task": tasks[1], "decision": "accept",
		"note": "read it: the check script changes on purpose", "accept_protected": true}, nil); err != nil {
		t.Fatalf("the person's accept: %v", err)
	}
	step := waitTask(t, alice, tasks[1], "accepted")
	if _, err := alice.RepoSync(ctx, "lib", ""); err != nil {
		t.Fatal(err)
	}
	waitAlarm(t, alice, fmt.Sprintf("CHECKER lib: step 2 (task %s, accepted by founder)", step.ID))
}
