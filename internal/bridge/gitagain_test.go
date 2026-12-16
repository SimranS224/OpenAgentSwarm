package bridge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGitRunsARefWriteAgainAfterGitIsKilled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	b, ctx, repo := &Bridge{cfg: Config{Agent: "a"}}, context.Background(), t.TempDir()
	if _, err := b.git(ctx, repo, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.git(ctx, repo, "commit", "-q", "--allow-empty", "-m", "first"); err != nil {
		t.Fatal(err)
	}
	head, err := b.git(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	mark := filepath.Join(bin, "killed")
	// The fake hands off through the original PATH, so a git that is itself a wrapper calling git finds the real
	// one, and it refuses to run twice in one chain rather than call itself.
	fake := "#!/bin/sh\n[ -z \"$FAKE_GIT\" ] || exit 97\nFAKE_GIT=1\nexport FAKE_GIT\n" +
		"case \" $* \" in *\" branch \"*|*\" fetch \"*)\n" +
		"  if [ ! -e '" + mark + "' ]; then : > '" + mark + "'; kill -TERM $$; fi;;\nesac\n" +
		"PATH='" + os.Getenv("PATH") + "'\nexport PATH\nexec git \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err = b.git(ctx, repo, "branch", "-f", "oas-submit", head)
	if _, gone := os.Stat(mark); err != nil || gone != nil {
		t.Fatalf("branch -f after its git was killed: %v (killed: %v)", err, gone == nil)
	}
	if got, err := b.git(ctx, repo, "rev-parse", "oas-submit"); err != nil || got != head {
		t.Fatalf("oas-submit is %q (%v), want %s", got, err, head)
	}
	os.Remove(mark)
	if _, err := b.git(ctx, repo, "fetch", "nowhere"); !killed(err) || !strings.HasPrefix(err.Error(), "git fetch ") {
		t.Fatalf("a fetch whose git was killed: %v, want it said as killed, not run again", err)
	}
}
