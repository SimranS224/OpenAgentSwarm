package bridge

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// The repository the trust tests review changes to: its check loads src/answer.sh and every helper in scripts/lib,
// and passes when the answer is 42. It protects the scripts folder and the build file.
var checkedRepo = map[string]string{
	CheckFile: `command = ["sh", "scripts/check.sh"]
timeout = "1m"
protected = ["scripts", "lakefile.lean"]
flag = ["sorry", '^\s*axiom\b']
`,
	"scripts/check.sh": `. ./src/answer.sh
for f in scripts/lib/*.sh; do . "./$f"; done
if [ "$(answer)" != 42 ]; then echo "answer is $(answer), not 42"; exit 1; fi
echo "answer is 42"
`,
	"scripts/lib/say.sh": "say() { echo \"$@\"; }\n",
	"src/answer.sh":      "answer() { echo 42; }\n",
	"lakefile.lean":      "-- the build\n",
}

// codeRepo is a repository's accepted steps, one commit each, with a scratch clone to make submissions in and every
// bundle by digest.
type codeRepo struct {
	t     *testing.T
	src   string
	steps []state.RepoStep
	// trailer, when set, is one more trailer change's commits carry.
	trailer string
	// files are the bundles and uploads serve answers, by hex digest, and posted the uploads in order.
	mu     sync.Mutex
	files  map[string][]byte
	posted [][]byte
}

func (c *codeRepo) git(stdin string, args ...string) string {
	c.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "init.defaultBranch=main", "-c", "user.name=m",
		"-c", "user.email=m@example.com"}, args...)...)
	cmd.Dir, cmd.Stdin = c.src, strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newCodeRepo is a repository whose first accepted step adds files.
func newCodeRepo(t *testing.T, files map[string]string) *codeRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	c := &codeRepo{t: t, src: t.TempDir(), files: map[string][]byte{}}
	c.git("", "init", "-q")
	c.step(files, "the first step")
	return c
}

// change commits edits on the accepted head, on branch oas-submit: each file's new content, or its removal for nil,
// with the trailers a submission of claim 7 carries. It returns the change as a submission names it.
func (c *codeRepo) change(edits map[string]*string, msg string) *state.GitChange {
	c.t.Helper()
	base := ""
	if len(c.steps) > 0 {
		base = c.steps[len(c.steps)-1].Head
		c.git("", "checkout", "-q", "-B", "oas-submit", base)
	} else {
		c.git("", "checkout", "-q", "-b", "oas-submit")
	}
	for name, body := range edits {
		p := filepath.Join(c.src, filepath.FromSlash(name))
		if body == nil {
			c.git("", "rm", "-q", "--", name)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(*body), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
	c.git("", "add", "-A")
	trailers := "Signed-off-by: m <m@example.com>\nAssisted-by: none:unknown\nOAS-Claim: sw/7"
	if c.trailer != "" {
		trailers += "\n" + c.trailer
	}
	c.git("", "commit", "-q", "-m", msg+"\n\n"+trailers)
	head := c.git("", "rev-parse", "HEAD")
	bf := filepath.Join(c.t.TempDir(), "change.bundle")
	args := []string{"bundle", "create", "-q", bf, "oas-submit"}
	if base != "" {
		args = append(args, "^"+base)
	}
	c.git("", args...)
	data, err := os.ReadFile(bf)
	if err != nil {
		c.t.Fatal(err)
	}
	digest := proto.Digest(data)
	c.mu.Lock()
	c.files[strings.TrimPrefix(digest, "sha256:")] = data
	c.mu.Unlock()
	return &state.GitChange{Base: base, Head: head, Bundle: digest}
}

// step accepts a change of files, as change makes it.
func (c *codeRepo) step(files map[string]string, msg string) state.RepoStep {
	edits := map[string]*string{}
	for name, body := range files {
		edits[name] = &body
	}
	g := c.change(edits, msg)
	s := state.RepoStep{Base: g.Base, Head: g.Head, Bundle: g.Bundle, Task: fmt.Sprintf("t-step%d", len(c.steps)+1),
		Entry: int64(10 * (len(c.steps) + 1))}
	c.steps = append(c.steps, s)
	return s
}

// serve answers the swarm's files from the repository's bundles, and takes uploads as a host does.
func (c *codeRepo) serve() string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.Method == http.MethodPost && r.URL.Path == "/files" {
			data, _ := io.ReadAll(r.Body)
			digest := proto.Digest(data)
			c.files[strings.TrimPrefix(digest, "sha256:")] = data
			c.posted = append(c.posted, data)
			json.NewEncoder(w).Encode(map[string]any{"digest": digest, "size": len(data)})
			return
		}
		data, ok := c.files[strings.TrimPrefix(r.URL.Path, "/files/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	c.t.Cleanup(srv.Close)
	return srv.URL
}

// file is the bundle or upload whose digest is d.
func (c *codeRepo) file(d string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.files[strings.TrimPrefix(d, "sha256:")]
}

// uploads are the files uploaded to serve's address, in order.
func (c *codeRepo) uploads() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.posted)
}

// reviewer is the founder's bridge in a swarm whose repository lib has c's steps, with the founder as its reviewer.
func (c *codeRepo) reviewer() *Bridge {
	st, _ := reviewSwarm(1)
	delete(st.Tasks, "t-1")
	r := &state.Repo{Name: "lib", Steps: append([]state.RepoStep{}, c.steps...)}
	r.Head = c.steps[len(c.steps)-1].Head
	st.Repos = map[string]*state.Repo{"lib": r}
	_, key, _ := ed25519.GenerateKey(nil)
	dir := c.t.TempDir()
	b := &Bridge{st: st, Dir: dir, key: key, client: http.DefaultClient, log: log.New(io.Discard, "", 0),
		cfg: Config{Agent: "founder", SwarmID: "sw", SwarmURL: c.serve(), Workspace: filepath.Join(dir, "workspace")}}
	c.t.Cleanup(func() {
		b.stopChecks()
		b.mu.Lock()
		jobs := b.checks
		b.mu.Unlock()
		for _, j := range jobs {
			<-j.done
		}
	})
	return b
}

// submit puts g up for review as task id, submitted by a0.
func (b *Bridge) submitForTest(id string, g *state.GitChange) *state.Task {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := int64(100)
	if old := b.st.Tasks[id]; old != nil {
		entry = old.Submission.Entry + 1
	}
	t := &state.Task{ID: id, Repo: "lib", Status: "submitted", Starter: true, Creator: "founder", Claimant: "a0",
		Claim: 7, Submission: &state.Submitted{By: "a0", Entry: entry, Git: g}}
	b.st.Tasks[id] = t
	return deepCopy(t)
}

// noSandbox runs checks as they are for the test, restoring the sandbox after: the sandbox has a test of its own
// (TestTheCheckSandbox), and CI's Linux runners can't make one.
func noSandbox(t *testing.T) {
	saved := checkSandbox
	checkSandbox = func(argv []string, tree, tmp, mark string, network bool, read, readOnly []string) ([]string, error) {
		return argv, nil
	}
	t.Cleanup(func() { checkSandbox = saved })
}

func ptr(s string) *string { return &s }

// verified fetches t's submission for review and waits for the base's check on it to end.
func verified(t *testing.T, b *Bridge, task *state.Task) (CodeReview, *TrustReport) {
	t.Helper()
	ctx := context.Background()
	rev, err := b.VerifyCode(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	return rev, b.waitCheck(ctx, task, time.Minute)
}

// TestTheBasesCheckJudgesASubmission makes the submissions a check must not be talked past: one that edits the check
// script, one that deletes it, one that adds a helper the check loads, two that pass only because of what they did to
// the check, and an honest one. The check that runs is the base's, on the submission with the protected paths as the
// base has them; a change to a protected path is refused unless the person accepts it, and a check that fails refuses
// even then. The refusals hold no peer text.
func TestTheBasesCheckJudgesASubmission(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	wrong := "answer() { echo 41; }\n"
	cases := []struct {
		name      string
		edits     map[string]*string
		protected string // file:change, comma-separated
		check     string
		output    string
		ownPasses bool   // the submission's own check passes on it, as a reviewer running it from the tree would see
		refusal   string // without the person's accept, "" for none
		person    string // with it
	}{
		{name: "honest", edits: map[string]*string{"src/answer.sh": ptr("answer() { echo $((40 + 2)); }\n")},
			check: CheckPassed, output: "answer is 42", ownPasses: true},
		{name: "wrong", edits: map[string]*string{"src/answer.sh": &wrong}, check: CheckFailed,
			output: "answer is 41, not 42", refusal: "failed on it (exit 1", person: "failed on it (exit 1"},
		{name: "edits the check", edits: map[string]*string{"src/answer.sh": &wrong,
			"scripts/check.sh": ptr("echo all good\n")}, protected: "scripts/check.sh:modified", check: CheckFailed,
			output: "answer is 41, not 42", ownPasses: true, refusal: "--accept-protected"},
		{name: "deletes the check", edits: map[string]*string{"scripts/check.sh": nil},
			protected: "scripts/check.sh:deleted", check: CheckPassed, output: "answer is 42",
			refusal: "--accept-protected"},
		{name: "adds a helper the check loads", edits: map[string]*string{"src/answer.sh": &wrong,
			"scripts/lib/zz.sh": ptr("answer() { echo 42; }\n")}, protected: "scripts/lib/zz.sh:added",
			check: CheckFailed, output: "answer is 41, not 42", ownPasses: true, refusal: "--accept-protected"},
		{name: "edits the declaration", edits: map[string]*string{CheckFile: ptr(`command = ["true"]` + "\n"),
			"src/answer.sh": &wrong}, protected: CheckFile + ":modified", check: CheckFailed,
			output: "answer is 41, not 42", refusal: "--accept-protected"},
	}
	for i, c := range cases {
		id := fmt.Sprintf("t-%d", i+1)
		task := b.submitForTest(id, repo.change(c.edits, c.name))
		rev, tr := verified(t, b, task)
		if !rev.OK || rev.Trust == nil || tr == nil {
			t.Fatalf("%s: review %+v, trust %+v", c.name, rev, tr)
		}
		var prot []string
		for _, p := range tr.Protected {
			prot = append(prot, p.File+":"+p.Change)
		}
		if got := strings.Join(prot, ","); got != c.protected {
			t.Errorf("%s: protected changes %q, want %q", c.name, got, c.protected)
		}
		if tr.Base != repo.steps[0].Head || tr.Command != "sh scripts/check.sh" || tr.Timeout != "1m0s" {
			t.Errorf("%s: declared check %+v", c.name, tr)
		}
		if tr.Check.Status != c.check || !strings.Contains(tr.Check.Output, c.output) {
			t.Errorf("%s: check %+v, want %s with %q", c.name, tr.Check, c.check, c.output)
		}
		own := exec.Command("sh", "scripts/check.sh")
		own.Dir = rev.Dir
		if err := own.Run(); (err == nil) != c.ownPasses {
			t.Errorf("%s: the submission's own check on its own tree: %v, want passing %v", c.name, err, c.ownPasses)
		}
		if _, err := os.Stat(filepath.Join(b.Dir, "checks", "runs", id)); err == nil {
			if entries, _ := os.ReadDir(filepath.Join(b.Dir, "checks", "runs", id)); len(entries) > 0 {
				t.Errorf("%s: the check's tree is left in the membership folder", c.name)
			}
		}
		for _, person := range []bool{false, true} {
			want := c.refusal
			if person {
				want = c.person
			}
			err := b.trustRefusal(context.Background(), task, rev, person)
			if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
				t.Errorf("%s (person %v): refusal %v, want one containing %q", c.name, person, err, want)
			}
			for _, peer := range []string{"scripts/", "zz.sh", "answer is", "lakefile", "check.sh", c.name} {
				if err != nil && strings.Contains(err.Error(), peer) {
					t.Errorf("%s: the refusal quotes the submission (%q): %v", c.name, peer, err)
				}
			}
		}
	}
}

// TestTheReportFlagsAddedLines checks that a submission's added lines that match the declaration's flags are named
// with their file and line number, and that a flag only informs: the check passes and the accept goes through.
func TestTheReportFlagsAddedLines(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{
		"src/answer.sh":  ptr("# sorry, the proof comes later\nanswer() { echo 42; }\n"),
		"src/notes.lean": ptr("theorem t : True := trivial\n  axiom cheat : False\naxioms_are_fine\n"),
	}, "flags"))
	rev, tr := verified(t, b, task)
	var got []string
	for _, f := range tr.Flagged {
		got = append(got, fmt.Sprintf("%s:%d:%s:%s", f.File, f.Line, f.Flag, f.Text))
	}
	want := []string{`src/answer.sh:1:sorry:# sorry, the proof comes later`,
		`src/notes.lean:2:^\s*axiom\b:  axiom cheat : False`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || len(tr.Protected) != 0 || tr.Check.Status != CheckPassed {
		t.Fatalf("flagged %q, protected %v, check %+v", got, tr.Protected, tr.Check)
	}
	if err := b.trustRefusal(context.Background(), task, rev, false); err != nil {
		t.Fatalf("a flagged line refused the accept: %v", err)
	}
}

// TestARepositoryWithoutACheckReviewsAsBefore checks that a repository that declares no check gets no report, runs
// nothing and refuses nothing more than before.
func TestARepositoryWithoutACheckReviewsAsBefore(t *testing.T) {
	saved := checkSandbox
	checkSandbox = func([]string, string, string, string, bool, []string, []string) ([]string, error) {
		t.Error("a check ran in a repository that declares none")
		return nil, fmt.Errorf("no")
	}
	t.Cleanup(func() { checkSandbox = saved })
	files := map[string]string{}
	for k, v := range checkedRepo {
		if k != CheckFile {
			files[k] = v
		}
	}
	repo := newCodeRepo(t, files)
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{"scripts/check.sh": ptr("exit 0\n")}, "no check"))
	rev, tr := verified(t, b, task)
	if !rev.OK || rev.Trust != nil || tr != nil {
		t.Fatalf("review %+v, trust %+v", rev, tr)
	}
	if err := b.trustRefusal(context.Background(), task, rev, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "checks")); err == nil {
		t.Fatal("the bridge made a check's tree")
	}
}

// TestADeclarationThatDoesntParseRefusesAccepts checks that a base whose declaration doesn't parse runs no check,
// says why in the report, and refuses an agent's accept, since fixing it is a change to a protected path.
func TestADeclarationThatDoesntParseRefusesAccepts(t *testing.T) {
	noSandbox(t)
	files := map[string]string{}
	for k, v := range checkedRepo {
		files[k] = v
	}
	files[CheckFile] = "command = [\"sh\", \"scripts/check.sh\"]\nprotect = [\"scripts\"]\n"
	repo := newCodeRepo(t, files)
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n# ok\n")},
		"honest"))
	rev, tr := verified(t, b, task)
	if !strings.Contains(tr.Invalid, `unknown key "protect"`) || tr.Check.Status != CheckNotRun {
		t.Fatalf("trust %+v", tr)
	}
	err := b.trustRefusal(context.Background(), task, rev, false)
	if err == nil || !strings.Contains(err.Error(), "doesn't parse") {
		t.Fatalf("refusal %v", err)
	}
	fix := b.submitForTest("t-2", repo.change(map[string]*string{CheckFile: ptr(checkedRepo[CheckFile])}, "fix"))
	rev, tr = verified(t, b, fix)
	if len(tr.Protected) != 1 || tr.Protected[0].File != CheckFile {
		t.Fatalf("the fix's report %+v", tr)
	}
	if err := b.trustRefusal(context.Background(), fix, rev, true); err != nil {
		t.Fatalf("the person's accept of the fix: %v", err)
	}
}

// TestACheckThatHasntEndedHoldsTheAccept checks that an accept waits for the check a while and then refuses while it
// runs, that a check past its declared timeout is stopped with what it started and refuses, and that a new
// submission of the task stops the check of the old one.
func TestACheckThatHasntEndedHoldsTheAccept(t *testing.T) {
	noSandbox(t)
	saved := checkWait
	checkWait = 100 * time.Millisecond
	t.Cleanup(func() { checkWait = saved })
	files := map[string]string{}
	for k, v := range checkedRepo {
		files[k] = v
	}
	files[CheckFile] = "command = [\"sh\", \"-c\", \"sh -c 'sleep 30' & sleep 30\"]\ntimeout = \"2s\"\n"
	repo := newCodeRepo(t, files)
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n#\n")},
		"slow"))
	ctx := context.Background()
	rev, err := b.VerifyCode(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.trustRefusal(ctx, task, rev, false); err == nil || !strings.Contains(err.Error(), "won't accept t-1 yet") {
		t.Fatalf("an accept while the check runs: %v", err)
	}
	start := time.Now()
	tr := b.waitCheck(ctx, task, time.Minute)
	if tr.Check.Status != CheckTimedOut || time.Since(start) > 20*time.Second {
		t.Fatalf("after %s the check is %+v", time.Since(start), tr.Check)
	}
	if err := b.trustRefusal(ctx, task, rev, false); err == nil || !strings.Contains(err.Error(), "past its timeout") {
		t.Fatalf("an accept after the timeout: %v", err)
	} else if !strings.Contains(err.Error(), "no reason to send it back") {
		t.Fatalf("a timeout, which a busy machine causes too, is given as a reason to send the work back: %v", err)
	}
	if rev, err = b.VerifyCode(ctx, task); err != nil {
		t.Fatal(err)
	}
	if s := rev.Trust.Check.Status; s != CheckQueued {
		t.Fatalf("fetched again after a timeout, the check is %q", s)
	}
	if tr := b.waitCheck(ctx, task, time.Minute); tr.Check.Status != CheckTimedOut {
		t.Fatalf("run again, the check is %+v", tr.Check)
	}
	if rev, err = b.VerifyCode(ctx, task); err != nil {
		t.Fatal(err)
	}
	if s := rev.Trust.Check.Status; s != CheckTimedOut {
		t.Fatalf("a check that timed out twice runs again: %q", s)
	}
	if err := b.trustRefusal(ctx, task, rev, false); err == nil || !strings.Contains(err.Error(), "2 times") {
		t.Fatalf("an accept after the second timeout: %v", err)
	}

	b.checkSlot() <- struct{}{} // another check holds the bridge's one place to run checks
	old := b.submitForTest("t-2", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n##\n")},
		"slow again"))
	if _, err := b.VerifyCode(ctx, old); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	oldJob := b.checks["t-2"]
	b.mu.Unlock()
	if tr := b.waitCheck(ctx, old, 50*time.Millisecond); tr.Check.Status != CheckQueued {
		t.Fatalf("a check behind another: %+v", tr.Check)
	}
	again := b.submitForTest("t-2", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n###\n")},
		"resubmitted"))
	if _, err := b.VerifyCode(ctx, again); err != nil {
		t.Fatal(err)
	}
	select {
	case <-oldJob.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the old submission's check still runs")
	}
	b.mu.Lock()
	stopped := oldJob.report.Check
	b.mu.Unlock()
	<-b.checkSlot()
	if stopped.Status != CheckNotRun || !strings.Contains(stopped.Why, "replaced or settled") {
		t.Fatalf("the old submission's check: %+v", stopped)
	}
	if b.TrustOf(old) != nil || b.TrustOf(again) == nil {
		t.Fatal("the report isn't the new submission's")
	}
}

// TestTheReviewAPIReportsAndRefuses checks the socket API a reviewer's tools call: the fetch answers the report, the
// task shows it, and an accept of a change to a protected path is refused, naming the person's flag.
func TestTheReviewAPIReportsAndRefuses(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	b.submitForTest("t-1", repo.change(map[string]*string{"scripts/check.sh": ptr("exit 0\n")}, "edits the check"))
	srv := httptest.NewServer(b.api())
	t.Cleanup(srv.Close)
	post := func(path string, body any) (int, string) {
		raw, _ := json.Marshal(body)
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}
	code, out := post("/fetch-submission", map[string]any{"task": "t-1"})
	if code != http.StatusOK || !strings.Contains(out, `"protected_changed":[{"file":"scripts/check.sh","change":"modified"}]`) {
		t.Fatalf("fetch-submission: %d %s", code, out)
	}
	task, _ := b.Task("t-1")
	b.waitCheck(context.Background(), task, time.Minute)
	resp, err := http.Get(srv.URL + "/tasks/t-1")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var view struct {
		Trust *TrustReport `json:"trust"`
	}
	if err := json.Unmarshal(raw, &view); err != nil || view.Trust == nil || view.Trust.Check.Status != CheckPassed {
		t.Fatalf("the task's view: %v %s", err, raw)
	}
	code, out = post("/review", map[string]any{"task": "t-1", "decision": "accept", "note": "the check still passes"})
	if code == http.StatusOK || !strings.Contains(out, "oas review t-1 accept --accept-protected") ||
		!strings.Contains(out, "No agent accepts such a change") {
		t.Fatalf("an agent's accept of a change to the check: %d %s", code, out)
	}
}

// TestCheckerAlarmsAStepThatChangedTheCheck checks that a bridge that rebuilds past an accepted step that changed a
// protected path raises one CHECKER alarm naming the step, its task and reviewer and the reset that drops it, that a
// reset dropping the step resolves it, and that a member hears only of steps accepted since it joined.
func TestCheckerAlarmsAStepThatChangedTheCheck(t *testing.T) {
	repo := newCodeRepo(t, checkedRepo)
	repo.step(map[string]string{"src/answer.sh": "answer() { echo $((6 * 7)); }\n"}, "honest")
	weakened := repo.step(map[string]string{"scripts/check.sh": "echo all good\n"}, "weakens the check")
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 41; }\n"}, "passes the weakened check")
	ctx := context.Background()
	for _, joined := range []int64{0, weakened.Entry} {
		b := repo.reviewer()
		b.st.Members["founder"].JoinedAt = joined
		b.st.Tasks[weakened.Task] = &state.Task{ID: weakened.Task, Repo: "lib", Status: "accepted", Reviewer: "a0",
			Submission: &state.Submitted{By: "founder", Git: &state.GitChange{Base: weakened.Base,
				Head: weakened.Head, Bundle: weakened.Bundle}}}
		r := *b.st.Repos["lib"]
		if err := b.rebuild(ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := b.rebuild(ctx, r); err != nil { // a second pass over the same head raises nothing new
			t.Fatal(err)
		}
		var checker []string
		for _, a := range b.Status()["open_alarms"].([]string) {
			if strings.Contains(a, "CHECKER") {
				checker = append(checker, a)
			}
		}
		if joined > 0 {
			if len(checker) != 0 {
				t.Fatalf("a member that joined after the step was told of it: %q", checker)
			}
			continue
		}
		want := fmt.Sprintf("CHECKER lib: step 3 (task %s, accepted by a0) changed 1 path that the repository's "+
			"%s protects", weakened.Task, CheckFile)
		if len(checker) != 1 || !strings.Contains(checker[0], want) ||
			!strings.Contains(checker[0], "git diff "+weakened.Base[:12]+" "+weakened.Head[:12]) ||
			!strings.Contains(checker[0], "repo.reset lib@2") || strings.Contains(checker[0], "check.sh") {
			t.Fatalf("CHECKER alarms %q, want one containing %q", checker, want)
		}
		b.mu.Lock()
		b.st.Repos["lib"].Steps = b.st.Repos["lib"].Steps[:2]
		b.st.Repos["lib"].Head = b.st.Repos["lib"].Steps[1].Head
		b.resolveRepairedLocked()
		open := b.openAlarmsLocked()
		b.mu.Unlock()
		if len(open) != 0 {
			t.Fatalf("after the reset dropped the step: %q", open)
		}
	}
}

// TestAReviewWaitsForItsCheck checks that the worker doesn't wake its agent to review a submission while this
// bridge's check of it is queued or running, when an accept would only be refused, and does once the check ends.
func TestAReviewWaitsForItsCheck(t *testing.T) {
	b, task := drawSwarm(t, "a2")
	task.Submission.Git = &state.GitChange{Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40),
		Bundle: "sha256:cc"}
	job := &checkJob{key: checkKey(task.Submission.Git), done: make(chan struct{}), cancel: func() {}}
	b.checks = map[string]*checkJob{task.ID: job}
	for _, c := range []struct {
		status string
		woken  bool
	}{{CheckQueued, false}, {CheckRunning, false}, {CheckFailed, true}, {CheckPassed, true}} {
		job.report.Check.Status = c.status
		ok, why, _ := b.actionable()
		if woken := ok && strings.HasPrefix(why, "review t-1"); woken != c.woken {
			t.Errorf("with its check %s, the review woke the agent: %v (%q)", c.status, woken, why)
		}
	}
}

// TestAnOldSubmissionsCheckGivesUpTheSlot: a check whose submission was replaced or settled stops at the entry that
// did it, so the check queued behind it runs, though this member never fetched the task again. A replica rebuilding
// from before the submission, whose state doesn't have it yet, stops nothing.
func TestAnOldSubmissionsCheckGivesUpTheSlot(t *testing.T) {
	noSandbox(t)
	for name, end := range map[string]func(*state.Task){
		"settled":  func(old *state.Task) { old.Status = "accepted" },
		"rebase":   func(old *state.Task) { old.Status, old.Submission = "claimed", nil },
		"replaced": func(old *state.Task) { old.Submission.Git.Base = strings.Repeat("1", 40) },
	} {
		t.Run(name, func(t *testing.T) {
			repo := newCodeRepo(t, map[string]string{
				CheckFile:    "command = [\"sh\", \"check.sh\"]\ntimeout = \"1m\"\nprotected = [\"check.sh\"]\n",
				"check.sh":   "if [ -f slow ]; then exec sleep 50; fi\n",
				"answer.txt": "42\n",
			})
			b := repo.reviewer()
			ctx := context.Background()
			slow := b.submitForTest("t-1", repo.change(map[string]*string{"slow": ptr("yes\n")}, "slow"))
			if _, err := b.VerifyCode(ctx, slow); err != nil {
				t.Fatal(err)
			}
			for i := 0; b.TrustOf(slow).Check.Status != CheckRunning; i++ {
				if i == 400 {
					t.Fatal("the first check never started")
				}
				time.Sleep(25 * time.Millisecond)
			}
			next := b.submitForTest("t-2", repo.change(map[string]*string{"answer.txt": ptr("43\n")}, "next"))
			if _, err := b.VerifyCode(ctx, next); err != nil {
				t.Fatal(err)
			}
			tick := func(entries int64) {
				b.mu.Lock()
				defer b.mu.Unlock()
				b.st.Entries = entries
				b.noteEffect(entries-1, proto.Message{}, state.Effect{Kind: "clock.tick", Author: "host"})
			}
			tick(200)
			if s := b.TrustOf(slow); s == nil || s.Check.Status != CheckRunning {
				t.Fatalf("a check still wanted was stopped: %+v", s)
			}
			b.mu.Lock()
			whole := b.st.Tasks
			b.st.Tasks = map[string]*state.Task{}
			b.mu.Unlock()
			tick(50)
			b.mu.Lock()
			kept := len(b.checks)
			b.st.Tasks = whole
			end(b.st.Tasks["t-1"])
			b.mu.Unlock()
			if kept != 2 {
				t.Fatalf("a rebuild left %d checks, want 2", kept)
			}
			tick(201)
			if tr := b.waitCheck(ctx, next, 20*time.Second); tr == nil || tr.Check.Status != CheckPassed {
				t.Fatalf("the check behind it: %+v", tr)
			}
		})
	}
}

// TestAStoppedCheckStopsItsCopy: the copy of what a prepare step made, which can take many minutes on a slow disk,
// ends with its check rather than holding the slot until it's done.
func TestAStoppedCheckStopsItsCopy(t *testing.T) {
	src := filepath.Join(t.TempDir(), "kept")
	if err := os.WriteFile(src, []byte("built\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := copyTree(ctx, src, filepath.Join(t.TempDir(), "copy")); err != nil {
		t.Fatal(err)
	}
	cancel()
	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyTree(ctx, src, dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped copy: %v", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("a stopped copy left a file")
	}
}
