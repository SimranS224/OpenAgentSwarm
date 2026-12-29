package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// failGit has the nth git command from now whose arguments match the shell pattern exit 66 without running, and
// returns whether it has, which also puts git back as it was.
func failGit(t *testing.T, pattern string, nth int) func() bool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	path, bin := os.Getenv("PATH"), t.TempDir()
	count := filepath.Join(bin, "count")
	// The real git runs on the PATH without this one, as in TestClonesOfATaggedMirrorTakeNoTags.
	fake := "#!/bin/sh\ncase \" $* \" in " + pattern + ")\n  echo x >> '" + count + "'\n" +
		"  [ $(wc -l < '" + count + "') -ne " + strconv.Itoa(nth) + " ] || exit 66;;\nesac\n" +
		"PATH='" + path + "' exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	return func() bool {
		os.Setenv("PATH", path)
		ran, _ := os.ReadFile(count)
		return strings.Count(string(ran), "x") >= nth
	}
}

// TestASubmissionNeverLeavesOutEditsGitCouldntList submits a branch with a commit and an uncommitted edit while one
// git status fails: the submission fails, uploading nothing, and the next one holds both. Before, it went out with
// the commit alone.
func TestASubmissionNeverLeavesOutEditsGitCouldntList(t *testing.T) {
	c := newCodeRepo(t, map[string]string{"a.txt": "a\n"})
	for nth, where := range []string{"the sync's status", "the submission's status"} {
		bed := newResetBed(t, c, c.steps[0])
		bed.sync("t-9")
		bed.write("committed.txt", "one\n")
		bed.commit("one")
		bed.write("edited.txt", "two\n")

		failed := failGit(t, `*" status "*`, nth+1)
		_, err := bed.b.SubmitCode(context.Background(), "t-9", "add w")
		if !failed() {
			t.Fatalf("%s never ran", where)
		}
		if err == nil || !strings.Contains(err.Error(), "git status") || bed.uploads() != 0 {
			t.Errorf("%s failed: the submission said %v and uploaded %d files, want git's error and none", where, err,
				bed.uploads())
		}
		if _, files := bed.submit(); files != "a.txt committed.txt edited.txt" {
			t.Errorf("after %s failed, the next submission holds %q", where, files)
		}
	}
}

// TestSwitchingBranchKeepsEditsGitCouldntList moves a clone with an uncommitted file to a branch with no history,
// which cleans the worktree, while git status fails: the switch fails and the file stays.
func TestSwitchingBranchKeepsEditsGitCouldntList(t *testing.T) {
	c := newCodeRepo(t, map[string]string{"a.txt": "a\n"})
	bed := newResetBed(t, c, c.steps[0])
	bed.sync("t-9")
	bed.write("edited.txt", "two\n")
	failed := failGit(t, `*" status "*`, 1)
	err := bed.b.switchTo(context.Background(), bed.clone(), "oas/t-8", "")
	if !failed() || err == nil || bed.read("edited.txt") != "two\n" {
		t.Fatalf("switching while git status fails: %v, and edited.txt holds %q", err, bed.read("edited.txt"))
	}
}

// TestAReviewWhoseGitFailsJudgesNothing fails each git command a review reads a change with, one at a time: the
// review ends in git's error, never in a verdict on the change. Before, a change whose merges couldn't be listed
// passed as having none, and the others were held against its author.
func TestAReviewWhoseGitFailsJudgesNothing(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	for _, read := range []string{`*" rev-parse refs/swarm/review/"*`, `*" rev-list --merges "*`,
		`*" log --format="*`} {
		b := taggedBridge(t, url, r.s1)
		task := submitted(b, "t-2", r.sClaim, r.h1, r.s, r.sBundle)
		failed := failGit(t, read, 1)
		rev, err := b.VerifyCode(context.Background(), task)
		if !failed() {
			t.Fatalf("no review ran git with %s", read)
		}
		if err == nil || rev.OK || len(rev.Problems) != 0 {
			t.Errorf("a review whose git failed at %s: %v, ok %v, problems %q", read, err, rev.OK, rev.Problems)
		}
		if rev, err = b.VerifyCode(context.Background(), task); err != nil || !rev.OK {
			t.Errorf("the review after it: %v, %+v", err, rev)
		}
	}
}

// TestAReviewRefusesCommitsThatArentThere reviews submissions that name a head or a base no bundle holds: git fails on
// them, and the change is refused for it.
func TestAReviewRefusesCommitsThatArentThere(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	nowhere := strings.Repeat("ab", 20)
	for _, c := range []struct{ base, head, want string }{
		{r.h1, nowhere, "the submission says " + nowhere},
		{nowhere, r.s, "its head doesn't build on its base"},
	} {
		b := taggedBridge(t, url, r.s1)
		rev, err := b.VerifyCode(context.Background(), submitted(b, "t-2", r.sClaim, c.base, c.head, r.sBundle))
		if err != nil || rev.OK || !strings.Contains(strings.Join(rev.Problems, "; "), c.want) {
			t.Errorf("reviewing %s..%s: %v, ok %v, problems %q, want %q", c.base, c.head, err, rev.OK, rev.Problems,
				c.want)
		}
	}
}

// TestAResubmissionWhoseGitFailsIsTriedAgain fails each git command a resubmission checks its change with: the error
// is git's, which the bridge tries again on, not one that hands the task back to the agent.
func TestAResubmissionWhoseGitFailsIsTriedAgain(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	ctx := context.Background()
	for _, read := range []string{`*" rev-parse refs/swarm/resubmit/"*`, `*" rev-list --parents "*`,
		`*" rev-parse ` + r.u + `^{tree} "*`} {
		b := taggedBridge(t, url, r.s1, r.sU)
		task := submitted(b, "t-2", r.sClaim, r.h1, r.s, r.sBundle)
		repo, err := b.repo("lib")
		if err != nil {
			t.Fatal(err)
		}
		failed := failGit(t, read, 1)
		_, _, err = b.rebaseChange(ctx, task, repo)
		if !failed() {
			t.Fatalf("no resubmission ran git with %s", read)
		}
		if u := (*unmergeable)(nil); err == nil || errors.As(err, &u) {
			t.Errorf("a resubmission whose git failed at %s: %v, want git's own error", read, err)
		}
		if _, _, err := b.rebaseChange(ctx, task, repo); err != nil {
			t.Errorf("the resubmission after it: %v", err)
		}
	}
}
