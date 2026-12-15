package bridge

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

const taggedSwarm = "swarm-tags"

// taggedRepo is a repository whose submissions' bundles carry tags, as a modified client can make them. h1 is its
// first step; s builds on h1, and its bundle tags s as origin/main, a name git resolves before the remote-tracking
// branch; t builds on s, and its bundle tags t as v1 (annotated); u builds on h1 apart from s.
type taggedRepo struct {
	lib                libSteps
	h1, s, t, u        string
	s1, s2, s3, sU     state.RepoStep // the steps that accept h1, s, t and u
	sBundle, tBundle   string
	sClaim, tClaim     int64
	sMessage, tMessage string
}

func newTaggedRepo(t *testing.T) taggedRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	src := t.TempDir()
	g := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "init.defaultBranch=main", "-c", "user.name=m", "-c",
			"user.email=m@example.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir, cmd.Stdin = src, strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	r := taggedRepo{lib: libSteps{files: map[string][]byte{}}, sClaim: 7, tClaim: 8}
	stamp := func(subject string, claim int64) string {
		return fmt.Sprintf("%s\n\nSigned-off-by: a0 <a0@example.com>\nAssisted-by: test\nOAS-Claim: %s/%d\n", subject,
			taggedSwarm, claim)
	}
	r.sMessage, r.tMessage = stamp("add s", r.sClaim), stamp("add t", r.tClaim)
	var in strings.Builder
	commit := func(mark int, branch, from, msg, file string) {
		fmt.Fprintf(&in, "commit refs/heads/%s\nmark :%d\ncommitter m <m@example.com> 1700000000 +0000\ndata %d\n%s\n",
			branch, mark, len(msg), msg)
		if from != "" {
			fmt.Fprintf(&in, "from %s\n", from)
		}
		fmt.Fprintf(&in, "M 644 inline %s\ndata 2\n%s\n\n", file, file[:1])
	}
	g("", "init", "-q")
	commit(1, "main", "", "add a", "a.txt")
	commit(2, "main", "", r.sMessage, "s.txt")
	commit(3, "main", "", r.tMessage, "t.txt")
	commit(4, "other", ":1", "add u", "u.txt")
	g(in.String(), "fast-import", "--quiet")
	r.h1, r.s, r.t, r.u = g("", "rev-parse", "main~2"), g("", "rev-parse", "main~1"), g("", "rev-parse", "main"),
		g("", "rev-parse", "other")
	bundle := func(tip string, refs ...string) string {
		f := filepath.Join(src, "step.bundle")
		g("", "update-ref", "refs/heads/oas-submit", tip)
		g("", append([]string{"bundle", "create", "-q", f, "oas-submit"}, refs...)...)
		for _, ref := range refs {
			if strings.HasPrefix(ref, "refs/tags/") && !strings.Contains(g("", "bundle", "list-heads", f), " "+ref) {
				t.Fatalf("the bundle of %s doesn't carry %s", tip, ref)
			}
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		digest := proto.Digest(data)
		r.lib.files[strings.TrimPrefix(digest, "sha256:")] = data
		return digest
	}
	g("", "update-ref", "refs/tags/origin/main", r.s)
	g("", "tag", "-a", "-m", "v1", "v1", r.t)
	r.sBundle = bundle(r.s, "refs/tags/origin/main", "^"+r.h1)
	r.tBundle = bundle(r.t, "refs/tags/v1", "^"+r.s)
	r.s1 = state.RepoStep{Head: r.h1, Bundle: bundle(r.h1), Task: "t-1"}
	r.s2 = state.RepoStep{Base: r.h1, Head: r.s, Bundle: r.sBundle, Task: "t-2"}
	r.s3 = state.RepoStep{Base: r.s, Head: r.t, Bundle: r.tBundle, Task: "t-3"}
	r.sU = state.RepoStep{Base: r.h1, Head: r.u, Bundle: bundle(r.u, "^"+r.h1), Task: "t-4"}
	return r
}

// taggedBridge is a1's bridge on a fresh membership folder, in a swarm whose repository lib has accepted steps.
func taggedBridge(t *testing.T, url string, steps ...state.RepoStep) *Bridge {
	st, _ := reviewSwarm(2)
	_, key, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	b := &Bridge{st: st, Dir: dir, key: key, client: http.DefaultClient, cfg: Config{Agent: "a1",
		SwarmID: taggedSwarm, SwarmURL: url, Workspace: filepath.Join(dir, "workspace")}}
	accept(b, steps...)
	return b
}

// accept sets lib's steps, its head the last one's.
func accept(b *Bridge, steps ...state.RepoStep) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.st.Repos = map[string]*state.Repo{"lib": {Name: "lib", Steps: steps, Head: steps[len(steps)-1].Head}}
}

// submitted records a0's submission of a change to lib, for the claim whose trailer its commit carries.
func submitted(b *Bridge, id string, claim int64, base, head, bundle string) *state.Task {
	task := &state.Task{ID: id, Repo: "lib", Status: "submitted", Claimant: "a0", Claim: claim,
		Submission: &state.Submitted{By: "a0", Entry: 42,
			Git: &state.GitChange{Base: base, Head: head, Bundle: bundle}}}
	b.mu.Lock()
	b.st.Tasks[id] = task
	b.mu.Unlock()
	return task
}

// noTags fails the test for each git directory that holds a tag.
func noTags(t *testing.T, b *Bridge, when string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		tags, err := b.git(context.Background(), d, "for-each-ref", "--format=%(refname)", "refs/tags/")
		if err != nil || tags != "" {
			t.Errorf("%s, %s holds the tags %q (%v)", when, d, tags, err)
		}
	}
}

// resolve is the commit name names in dir, as git resolves it.
func resolve(t *testing.T, b *Bridge, dir, name string) string {
	t.Helper()
	out, err := b.git(context.Background(), dir, "rev-parse", "--verify", "-q", name+"^{commit}")
	if err != nil {
		t.Fatalf("%s in %s: %v", name, dir, err)
	}
	return out
}

// syncedTo syncs b's clone of lib and checks that it sits at head, which origin/main names there, with no tags in the
// clone or the mirror.
func syncedTo(t *testing.T, b *Bridge, when, head string) {
	t.Helper()
	res, err := b.RepoSync(context.Background(), "lib", "")
	if err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	noTags(t, b, when, b.mirrorDir("lib"), res.Dir)
	for _, name := range []string{"HEAD", "origin/main"} {
		if got := resolve(t, b, res.Dir, name); got != head {
			t.Errorf("%s, %s in the clone is %s, not the accepted head %s", when, name, got, head)
		}
	}
}

// TestBundlesBringNoTags checks that tags a submitter puts in its bundle reach no git directory of the bridge's, by any
// path a bundle takes: a review's fetch into the mirror and its clone of it, a sync of the agent's clone from the
// mirror, a rebuild from the log's bundles, and a resubmission's fetch. One bundle tags its head origin/main, which git
// would resolve before the remote-tracking branch; another carries a tag of any other name. origin/main stays the
// accepted head everywhere.
func TestBundlesBringNoTags(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	ctx := context.Background()

	rev := taggedBridge(t, url, r.s1)
	for _, c := range []struct {
		task, base, head, bundle string
		claim                    int64
		accepted                 []state.RepoStep
	}{
		{"t-2", r.h1, r.s, r.sBundle, r.sClaim, []state.RepoStep{r.s1}},
		{"t-3", r.s, r.t, r.tBundle, r.tClaim, []state.RepoStep{r.s1, r.s2}},
	} {
		accept(rev, c.accepted...)
		cr, err := rev.VerifyCode(ctx, submitted(rev, c.task, c.claim, c.base, c.head, c.bundle))
		if err != nil || !cr.OK {
			t.Fatalf("reviewing %s: %v, %+v", c.task, err, cr)
		}
		when := "reviewing " + c.task
		noTags(t, rev, when, rev.mirrorDir("lib"), cr.Dir)
		if got := resolve(t, rev, cr.Dir, "HEAD"); got != c.head {
			t.Errorf("%s, the checkout is at %s, not the submission's head %s", when, got, c.head)
		}
		if got := resolve(t, rev, cr.Dir, "origin/main"); got != c.base {
			t.Errorf("%s, origin/main in the checkout is %s, not the accepted head %s", when, got, c.base)
		}
	}
	accept(rev, r.s1, r.s2, r.s3)
	syncedTo(t, rev, "syncing the reviewer's clone once both are accepted", r.t)

	syncedTo(t, taggedBridge(t, url, r.s1, r.s2, r.s3), "syncing a clone rebuilt from the log", r.t)

	author := taggedBridge(t, url, r.s1, r.sU)
	repo, err := author.repo("lib")
	if err != nil {
		t.Fatal(err)
	}
	task := submitted(author, "t-2", r.sClaim, r.h1, r.s, r.sBundle)
	if _, _, err := author.rebaseChange(ctx, task, repo); err != nil {
		t.Fatalf("resubmitting t-2 onto u: %v", err)
	}
	noTags(t, author, "resubmitting t-2", author.mirrorDir("lib"))
}

// TestTagsFromBeforeTheFixDontShadowTheHead checks a membership folder that took a bundle's tags before bundles were
// fetched without them: opening the mirror drops its tags, and a tag origin/main left in the agent's clone moves
// neither main nor a new task branch off the accepted head, since the bridge names it by its full ref.
func TestTagsFromBeforeTheFixDontShadowTheHead(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	ctx := context.Background()
	b := taggedBridge(t, url, r.s1, r.s2)
	res, err := b.RepoSync(ctx, "lib", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{b.mirrorDir("lib"), res.Dir} {
		for _, tag := range []string{"refs/tags/origin/main", "refs/tags/v1"} {
			if _, err := b.git(ctx, d, "update-ref", tag, r.s); err != nil {
				t.Fatal(err)
			}
		}
	}

	accept(b, r.s1, r.s2, r.s3)
	if res, err = b.RepoSync(ctx, "lib", ""); err != nil {
		t.Fatal(err)
	}
	noTags(t, b, "opening a mirror that held tags", b.mirrorDir("lib"))
	if got := resolve(t, b, res.Dir, "HEAD"); got != r.t {
		t.Errorf("a clone holding a tag origin/main synced to %s, not the accepted head %s", got, r.t)
	}

	b.mu.Lock()
	b.st.Tasks["t-9"] = &state.Task{ID: "t-9", Repo: "lib", Status: "claimed", Claimant: "a1", Claim: 9}
	b.mu.Unlock()
	if res, err = b.RepoSync(ctx, "lib", "t-9"); err != nil {
		t.Fatal(err)
	}
	if got := resolve(t, b, res.Dir, "HEAD"); res.Branch != "oas/t-9" || got != r.t {
		t.Errorf("a clone holding a tag origin/main began %q at %s, not the accepted head %s", res.Branch, got, r.t)
	}
}

// TestClonesOfATaggedMirrorTakeNoTags checks the review checkout's clone and the agent's clone's fetch on their own:
// each takes no tag even from a mirror that holds one, here one planted just before git reads the mirror.
func TestClonesOfATaggedMirrorTakeNoTags(t *testing.T) {
	r := newTaggedRepo(t)
	url, _ := r.lib.serve(t, nil)
	ctx := context.Background()
	b := taggedBridge(t, url, r.s1)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	bin := t.TempDir()
	// The real git runs on the PATH without this one: macOS's /usr/bin/git hands off through xcrun, which looks git up
	// on PATH again and would find this one.
	t.Setenv("OAS_TEST_GIT_PATH", os.Getenv("PATH"))
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+
		"case \" $* \" in *\" clone \"*|*\" fetch \"*\" origin \"*) "+
		"PATH=\"$OAS_TEST_GIT_PATH\" \""+real+"\" -C \""+b.mirrorDir("lib")+"\" update-ref refs/tags/origin/main "+r.s+
		" ;; esac\nPATH=\"$OAS_TEST_GIT_PATH\" exec \""+real+"\" \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	cr, err := b.VerifyCode(ctx, submitted(b, "t-2", r.sClaim, r.h1, r.s, r.sBundle))
	if err != nil || !cr.OK {
		t.Fatalf("reviewing t-2: %v, %+v", err, cr)
	}
	noTags(t, b, "cloning a tagged mirror for review", cr.Dir)
	if got := resolve(t, b, cr.Dir, "origin/main"); got != r.h1 {
		t.Errorf("in a review checkout cloned from a tagged mirror, origin/main is %s, not the accepted head %s",
			got, r.h1)
	}

	accept(b, r.s1, r.s2, r.s3)
	res, err := b.RepoSync(ctx, "lib", "")
	if err != nil {
		t.Fatal(err)
	}
	noTags(t, b, "syncing from a tagged mirror", res.Dir)
	if got := resolve(t, b, res.Dir, "origin/main"); got != r.t {
		t.Errorf("in a clone synced from a tagged mirror, origin/main is %s, not the accepted head %s", got, r.t)
	}
}
