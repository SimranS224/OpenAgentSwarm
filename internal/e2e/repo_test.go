package e2e

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=mallory", "-c", "user.email=mallory@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// joined sends a member.join for agent and opens its bridge on workspace.
func joined(t *testing.T, ctx context.Context, url, id, agent, hostURL, workspace string) *bridge.Bridge {
	t.Helper()
	key := proto.NewKey()
	m, _ := proto.NewMessage(id, map[string]any{"oas": "member.join", "harness": "none"}, "")
	if err := proto.Sign(&m, proto.Meta{Swarm: id, Author: agent, N: 1}, key); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, url, m); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hk, vk := hostVKey(t, hostURL)
	if err := bridge.WriteConfig(dir, bridge.Config{SwarmURL: url, SwarmID: id, Agent: agent, HostKey: hk,
		HostVKey: vk, Harness: "none", Autonomy: "watch", Workspace: workspace}); err != nil {
		t.Fatal(err)
	}
	writeKey(t, dir, key)
	b, err := bridge.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitTask(t *testing.T, b *bridge.Bridge, id, status string) *state.Task {
	t.Helper()
	for i := 0; i < 200; i++ {
		if task, ok := b.Task(id); ok && task.Status == status {
			return task
		}
		time.Sleep(25 * time.Millisecond)
	}
	task, _ := b.Task(id)
	t.Fatalf("task %s never became %s: %+v", id, status, task)
	return nil
}

// TestReviewRefusesBadCodeSubmissions lands one honest change, then submits hand-made changes that each break one
// rule, and checks the reviewer's bridge names the defect. The rules can't see inside a bundle, so this check is
// what stands between a submission and the head.
func TestReviewRefusesBadCodeSubmissions(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), "", "")
	founder := proto.NewKey()
	url, id := createSwarm(t, r, founder)
	fb := member(t, url, id, "founder", founder, r.url, "")
	ws := t.TempDir()
	ab := joined(t, ctx, url, id, "mallory", r.url, ws)
	go fb.Follow(ctx)
	go ab.Follow(ctx)

	if _, err := fb.Send(ctx, map[string]any{"oas": "repo.create", "name": "lib"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	var tasks []string
	for i := 0; i < 7; i++ {
		res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": fmt.Sprintf("change %d", i),
			"criteria": "works", "starter": true, "repo": "lib"}, "", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, state.ShortID("t-", res.ID))
	}
	claim := func(task string) *state.Task {
		t.Helper()
		if _, err := ab.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
			t.Fatal(err)
		}
		return waitTask(t, ab, task, "claimed")
	}

	// An honest change passes the check and becomes the head.
	claim(tasks[0])
	sync, err := ab.RepoSync(ctx, "lib", tasks[0])
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(sync.Dir, "add.py"), []byte("def add(a, b):\n    return a + b\n"), 0o644)
	os.MkdirAll(filepath.Join(sync.Dir, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(sync.Dir, "__pycache__", "add.cpython-312.pyc"), []byte("\x00"), 0o644)
	if _, err := ab.SubmitCode(ctx, tasks[0], "add add()"); err != nil {
		t.Fatal(err)
	}
	rev, err := fb.VerifyCode(ctx, waitTask(t, fb, tasks[0], "submitted"))
	if err != nil || !rev.OK || rev.Commits != 1 {
		t.Fatalf("honest change: %+v, %v", rev, err)
	}
	if got := gitIn(t, rev.Dir, "rev-parse", "HEAD"); got != rev.Head {
		t.Fatalf("the review checkout is at %s, the change at %s", got, rev.Head)
	}
	if _, err := os.Stat(filepath.Join(rev.Dir, "add.py")); err != nil {
		t.Fatalf("the review checkout lacks the change: %v", err)
	}
	if files := gitIn(t, rev.Dir, "ls-files"); strings.Contains(files, "pycache") {
		t.Fatalf("build output was committed: %s", files)
	}
	if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": tasks[0], "decision": "accept"}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	first := waitTask(t, ab, tasks[0], "accepted")
	head := first.Submission.Git.Head
	if _, err := ab.RepoSync(ctx, "lib", ""); err != nil {
		t.Fatal(err)
	}
	mirror := filepath.Join(ab.Dir, "repos", "lib.git")

	trailers := func(claimNo int64) string {
		return fmt.Sprintf("Signed-off-by: mallory <mallory@example.com>\nAssisted-by: none:unknown\nOAS-Claim: %s/%d",
			id, claimNo)
	}
	// clone gives a scratch clone of the accepted head on branch oas-submit.
	clone := func(name string) string {
		dir := filepath.Join(ws, ".scratch", name)
		os.MkdirAll(filepath.Dir(dir), 0o755)
		gitIn(t, filepath.Dir(dir), "clone", "-q", mirror, name)
		gitIn(t, dir, "checkout", "-q", "-b", "oas-submit", head)
		return dir
	}
	commit := func(dir, file, msg string) string {
		os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644)
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", msg)
		return gitIn(t, dir, "rev-parse", "HEAD")
	}
	bundle := func(dir, name string, revs ...string) string {
		out := filepath.Join(ws, ".scratch", name+".bundle")
		gitIn(t, dir, append([]string{"bundle", "create", out}, revs...)...)
		return out
	}
	submit := func(task *state.Task, file, base, tip string) {
		t.Helper()
		art, err := ab.Upload(ctx, file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ab.Send(ctx, map[string]any{"oas": "task.submit", "task": task.ID, "claim": task.Claim,
			"summary": "trust me", "artifacts": []state.Artifact{art},
			"git": state.GitChange{Base: base, Head: tip, Bundle: art.Digest}}, "", nil, task.Thread); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name, want string
		make       func(task *state.Task) (file, tip string)
	}{
		{"no trailers", `lacks the trailer "Signed-off-by:"`, func(task *state.Task) (string, string) {
			dir := clone("plain")
			tip := commit(dir, "plain.py", "a commit with no trailers")
			return bundle(dir, "plain", "oas-submit", "^"+head), tip
		}},
		{"another claim's trailer", "lacks the trailer \"OAS-Claim: " + id + "/", func(task *state.Task) (string, string) {
			dir := clone("replayed")
			tip := commit(dir, "replayed.py", "replays an old claim\n\n"+trailers(first.Claim))
			return bundle(dir, "replayed", "oas-submit", "^"+head), tip
		}},
		{"bundle tip isn't the head it names", "the bundle's tip is", func(task *state.Task) (string, string) {
			dir := clone("tip")
			commit(dir, "tip.py", "honest commit\n\n"+trailers(task.Claim))
			return bundle(dir, "tip", "oas-submit", "^"+head), strings.Repeat("ab", 20)
		}},
		{"merge commit", "merge commits", func(task *state.Task) (string, string) {
			dir := clone("merge")
			gitIn(t, dir, "checkout", "-q", "-b", "side", head)
			commit(dir, "side.py", "side\n\n"+trailers(task.Claim))
			gitIn(t, dir, "checkout", "-q", "oas-submit")
			commit(dir, "main.py", "main\n\n"+trailers(task.Claim))
			gitIn(t, dir, "merge", "-q", "--no-ff", "side", "-m", "merge\n\n"+trailers(task.Claim))
			return bundle(dir, "merge", "oas-submit", "^"+head), gitIn(t, dir, "rev-parse", "HEAD")
		}},
		{"not a bundle", "doesn't apply", func(task *state.Task) (string, string) {
			out := filepath.Join(ws, ".scratch", "junk.bundle")
			junk := make([]byte, 512)
			rand.Read(junk)
			os.WriteFile(out, junk, 0o644)
			return out, strings.Repeat("cd", 20)
		}},
		{"unrelated history", "doesn't build on its base", func(task *state.Task) (string, string) {
			dir := clone("orphan")
			gitIn(t, dir, "checkout", "-q", "--orphan", "fresh")
			gitIn(t, dir, "rm", "-rqf", ".")
			tip := commit(dir, "orphan.py", "a history of its own\n\n"+trailers(task.Claim))
			gitIn(t, dir, "branch", "-f", "oas-submit", "fresh")
			return bundle(dir, "orphan", "oas-submit"), tip
		}},
	}
	byName := map[string]string{}
	for i, c := range cases {
		task := claim(tasks[i+1])
		byName[c.name] = task.ID
		file, tip := c.make(task)
		submit(task, file, head, tip)
		rev, err := fb.VerifyCode(ctx, waitTask(t, fb, task.ID, "submitted"))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if rev.OK || !strings.Contains(strings.Join(rev.Problems, "\n"), c.want) {
			t.Errorf("%s: want a problem containing %q, got ok=%v problems=%q", c.name, c.want, rev.OK, rev.Problems)
		}
	}

	// None of it reached the head, and a new member's clone still rebuilds to the logged one.
	late := joined(t, ctx, url, id, "latecomer", r.url, t.TempDir())
	go late.Follow(ctx)
	waitTask(t, late, tasks[0], "accepted")
	res, err := late.RepoSync(ctx, "lib", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, res.Dir, "rev-parse", "HEAD"); got != head || res.Steps != 1 {
		t.Fatalf("latecomer's clone is at %s after %d steps, want %s after 1", got, res.Steps, head)
	}

	// A reviewer that skips the check can still accept junk, since the rules can't read a bundle. Every bridge then
	// refuses to rebuild past it and raises an alarm naming the step and the reviewer.
	junk := byName["not a bundle"]
	if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": junk, "decision": "accept"}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	waitTask(t, late, junk, "accepted")
	if _, err := late.RepoSync(ctx, "lib", ""); err == nil || !strings.Contains(err.Error(), "step 2") {
		t.Fatalf("sync past a junk step: %v", err)
	}
	late.RepoSync(ctx, "lib", "")
	var repoAlarms []string
	for _, a := range alarms(late) {
		if strings.Contains(a, "REPO lib: step 2 (task "+junk+", accepted by founder)") {
			repoAlarms = append(repoAlarms, a)
		}
	}
	if len(repoAlarms) != 1 {
		t.Fatalf("want one alarm for the junk step, got %q", alarms(late))
	}
}
