package bridge

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestStatusShowsARepositoryRebuild checks that oas status says which repository the bridge is rebuilding from its
// bundles and how far it has got, so a command waiting on it can say so, and that it says nothing once it's done.
func TestStatusShowsARepositoryRebuild(t *testing.T) {
	st, _ := reviewSwarm(1)
	b := &Bridge{st: st, Dir: t.TempDir(), cfg: Config{Agent: "a0"}}
	lib := state.Repo{Name: "lib", Steps: make([]state.RepoStep, 1401)}
	b.rebuildAt(lib, 1300, 1256)
	if got, _ := b.Status()["repo_rebuild"].(RepoRebuild); got != (RepoRebuild{Repo: "lib", Done: 1300, Steps: 1401,
		Kept: 1256}) {
		t.Fatalf("mid-rebuild, status says %+v", b.Status()["repo_rebuild"])
	}
	if err := b.rebuild(context.Background(), state.Repo{Name: "empty"}); err != nil {
		t.Fatal(err)
	}
	if got, ok := b.Status()["repo_rebuild"]; ok {
		t.Fatalf("after the rebuild, status still says %+v", got)
	}
}

// libSteps are the accepted steps of a repository, one commit each, with each step's bundle by digest.
type libSteps struct {
	steps []state.RepoStep
	files map[string][]byte
}

var (
	libOnce  sync.Once
	libBuilt libSteps
)

// testLib builds, once per run, a repository of 60 accepted steps.
func testLib(t *testing.T) libSteps {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	libOnce.Do(func() {
		src, err := os.MkdirTemp("", "oas-lib-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(src)
		g := func(stdin string, args ...string) string {
			cmd := exec.Command("git", append([]string{"-c", "init.defaultBranch=main"}, args...)...)
			cmd.Dir, cmd.Stdin = src, strings.NewReader(stdin)
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		g("", "init", "-q")
		var in strings.Builder
		for i := 0; i < 60; i++ {
			msg, body := fmt.Sprintf("step %d", i), fmt.Sprintf("step %d\n", i)
			fmt.Fprintf(&in, "commit refs/heads/main\ncommitter m <m@example.com> %d +0000\ndata %d\n%s\n"+
				"M 644 inline f%d.txt\ndata %d\n%s\n", 1700000000+i, len(msg), msg, i%7, len(body), body)
		}
		g(in.String(), "fast-import", "--quiet")
		lib := libSteps{files: map[string][]byte{}}
		base := ""
		for _, head := range strings.Fields(g("", "rev-list", "--reverse", "main")) {
			bf := filepath.Join(src, "step.bundle")
			g("", "update-ref", "refs/heads/oas-submit", head)
			args := []string{"bundle", "create", "-q", bf, "oas-submit"}
			if base != "" {
				args = append(args, "^"+base)
			}
			g("", args...)
			data, _ := os.ReadFile(bf)
			digest := proto.Digest(data)
			lib.files[strings.TrimPrefix(digest, "sha256:")] = data
			lib.steps = append(lib.steps, state.RepoStep{Base: base, Head: head, Bundle: digest,
				Task: fmt.Sprintf("t-%d", len(lib.steps)+1)})
			base = head
		}
		libBuilt = lib
	})
	if len(libBuilt.steps) != 60 {
		t.Fatal("the test repository wasn't built")
	}
	return libBuilt
}

// serve answers the swarm's files from lib's bundles, calling hold, if set, with each download's number before
// answering it. It returns the swarm's address and the count of downloads.
func (lib libSteps) serve(t *testing.T, hold func(n int64)) (string, *atomic.Int64) {
	var got atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := got.Add(1)
		if hold != nil {
			hold(n)
		}
		w.Write(lib.files[strings.TrimPrefix(r.URL.Path, "/files/")])
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &got
}

// libBridge is a bridge on the membership folder dir whose swarm has accepted lib's first n steps.
func libBridge(dir, url string, lib libSteps, n int) *Bridge {
	st, _ := reviewSwarm(1)
	r := &state.Repo{Name: "lib", Steps: lib.steps[:n]}
	if n > 0 {
		r.Head = lib.steps[n-1].Head
	}
	st.Repos = map[string]*state.Repo{"lib": r}
	_, key, _ := ed25519.GenerateKey(nil)
	return &Bridge{st: st, Dir: dir, key: key, client: http.DefaultClient,
		cfg: Config{Agent: "a0", SwarmURL: url, Workspace: filepath.Join(dir, "workspace")}}
}

// rebuildsShown runs f and returns every repo_rebuild the status showed meanwhile.
func rebuildsShown(b *Bridge, f func()) []RepoRebuild {
	stop, got := make(chan struct{}), make(chan []RepoRebuild)
	go func() {
		var seen []RepoRebuild
		for {
			select {
			case <-stop:
				got <- seen
				return
			default:
			}
			if rb, ok := b.Status()["repo_rebuild"].(RepoRebuild); ok {
				seen = append(seen, rb)
			}
			time.Sleep(100 * time.Microsecond)
		}
	}()
	f()
	close(stop)
	return <-got
}

// rebuildSpan says where the rebuilds shown went from and to.
func rebuildSpan(shown []RepoRebuild) string {
	if len(shown) == 0 {
		return "none"
	}
	return fmt.Sprintf("from %+v to %+v", shown[0], shown[len(shown)-1])
}

func mirrorHead(t *testing.T, b *Bridge) string {
	t.Helper()
	out, err := b.git(context.Background(), b.mirrorDir("lib"), "rev-parse", "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestARebuiltRepositoryIsKept checks that once oas repo list has rebuilt a repository, oas repo sync neither fetches
// a bundle again nor shows a rebuild, and that after more steps land a command applies only their bundles, saying
// how many of the steps it kept.
func TestARebuiltRepositoryIsKept(t *testing.T) {
	lib := testLib(t)
	url, downloads := lib.serve(t, nil)
	b := libBridge(t.TempDir(), url, lib, 50)
	ctx := context.Background()
	b.CheckRepos(ctx, true)
	if got := downloads.Load(); got != 50 {
		t.Fatalf("the first rebuild downloaded %d bundles of 50", got)
	}
	shown := rebuildsShown(b, func() {
		if _, err := b.RepoSync(ctx, "lib", ""); err != nil {
			t.Fatal(err)
		}
	})
	if len(shown) > 0 || downloads.Load() != 50 {
		t.Fatalf("oas repo sync after the rebuild showed a rebuild %d times (%s) and downloaded %d bundles",
			len(shown), rebuildSpan(shown), downloads.Load()-50)
	}
	b.mu.Lock()
	b.st.Repos["lib"] = &state.Repo{Name: "lib", Head: lib.steps[59].Head, Steps: lib.steps}
	b.mu.Unlock()
	shown = rebuildsShown(b, func() {
		if _, err := b.RepoSync(ctx, "lib", ""); err != nil {
			t.Fatal(err)
		}
	})
	if downloads.Load() != 60 || mirrorHead(t, b) != lib.steps[59].Head {
		t.Fatalf("with 10 more steps, the sync downloaded %d bundles", downloads.Load()-50)
	}
	for _, rb := range shown {
		if rb.Kept != 50 || rb.Steps != 60 || rb.Done < 50 {
			t.Fatalf("updating the repository, status said %+v", rb)
		}
	}
}

// TestRepoListSaysWhenItRebuilt checks oas repo list's rebuilt and checked: the first list applies the bundles and
// says rebuilt, a list right after it applies none and says only checked, and one after more steps landed says rebuilt
// again.
func TestRepoListSaysWhenItRebuilt(t *testing.T) {
	lib := testLib(t)
	url, downloads := lib.serve(t, nil)
	b := libBridge(t.TempDir(), url, lib, 50)
	srv := httptest.NewServer(b.api())
	t.Cleanup(srv.Close)
	list := func() (rebuilt, checked any) {
		t.Helper()
		rows, _ := getList[map[string]any](t, srv, "/repos")
		if len(rows) != 1 {
			t.Fatalf("oas repo list listed %v", rows)
		}
		return rows[0]["rebuilt"], rows[0]["checked"]
	}
	if rebuilt, checked := list(); rebuilt != true || checked != true || downloads.Load() != 50 {
		t.Fatalf("the first list: rebuilt %v, checked %v, %d bundles applied", rebuilt, checked, downloads.Load())
	}
	if rebuilt, checked := list(); rebuilt != false || checked != true || downloads.Load() != 50 {
		t.Fatalf("a list that applied nothing: rebuilt %v, checked %v", rebuilt, checked)
	}
	b.mu.Lock()
	b.st.Repos["lib"] = &state.Repo{Name: "lib", Head: lib.steps[59].Head, Steps: lib.steps}
	b.mu.Unlock()
	if rebuilt, checked := list(); rebuilt != true || checked != true || downloads.Load() != 60 {
		t.Fatalf("a list after 10 more steps: rebuilt %v, checked %v, %d more bundles applied", rebuilt, checked,
			downloads.Load()-50)
	}
}

// TestARestartedBridgeKeepsTheRebuiltRepository checks that a bridge started again on the membership folder finds
// the repository its last run rebuilt: oas repo list and sync fetch nothing and show no rebuild.
func TestARestartedBridgeKeepsTheRebuiltRepository(t *testing.T) {
	lib := testLib(t)
	url, downloads := lib.serve(t, nil)
	dir := t.TempDir()
	ctx := context.Background()
	libBridge(dir, url, lib, 60).CheckRepos(ctx, true)
	b := libBridge(dir, url, lib, 60)
	shown := rebuildsShown(b, func() {
		b.CheckRepos(ctx, true)
		if _, err := b.RepoSync(ctx, "lib", ""); err != nil {
			t.Fatal(err)
		}
	})
	if len(shown) > 0 || downloads.Load() != 60 {
		t.Fatalf("after a restart, oas repo list and sync showed a rebuild %d times (%s) and downloaded %d bundles",
			len(shown), rebuildSpan(shown), downloads.Load()-60)
	}
	if c := b.repoChecks["lib"]; c.Head != lib.steps[59].Head || c.Broken != nil {
		t.Fatalf("after a restart, oas repo list found %+v", c)
	}
}

// TestACommandDuringARebuildWaitsForIt checks that oas repo sync, coming while oas repo list rebuilds the repository,
// waits for that rebuild rather than going over the steps again: the progress the status shows never goes back, and
// each bundle is downloaded once.
func TestACommandDuringARebuildWaitsForIt(t *testing.T) {
	lib := testLib(t)
	held, release := make(chan struct{}), make(chan struct{})
	url, downloads := lib.serve(t, func(n int64) {
		if n == 30 {
			close(held)
			<-release
		}
	})
	b := libBridge(t.TempDir(), url, lib, 60)
	ctx := context.Background()
	var list sync.WaitGroup
	list.Add(1)
	go func() { defer list.Done(); b.CheckRepos(ctx, true) }()
	<-held
	shown := rebuildsShown(b, func() {
		synced := make(chan error)
		go func() { _, err := b.RepoSync(ctx, "lib", ""); synced <- err }()
		time.Sleep(50 * time.Millisecond)
		close(release)
		if err := <-synced; err != nil {
			t.Error(err)
		}
		list.Wait()
	})
	for i := 1; i < len(shown); i++ {
		if shown[i].Done < shown[i-1].Done {
			t.Fatalf("oas repo sync went over the steps again: the status went from %+v to %+v", shown[i-1], shown[i])
		}
	}
	if downloads.Load() != 60 || mirrorHead(t, b) != lib.steps[59].Head {
		t.Fatalf("60 steps took %d downloads", downloads.Load())
	}
}

// waitersFor is how many callers wait for the sync of repo's mirror under way.
func waitersFor(b *Bridge, repo string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if f := b.mirrorSyncs[repo]; f != nil {
		return f.waiters
	}
	return 0
}

// TestARebuildOutlivesTheCommandThatStartedIt checks that when the command that started a rebuild gives up (its
// person pressed Ctrl-C, or the harness timed the tool call out) while another command waits for it, the rebuild goes
// on for the other: nothing is downloaded twice, and no step is taken for broken.
func TestARebuildOutlivesTheCommandThatStartedIt(t *testing.T) {
	lib := testLib(t)
	held, release := make(chan struct{}), make(chan struct{})
	url, downloads := lib.serve(t, func(n int64) {
		if n == 30 {
			close(held)
			<-release
		}
	})
	b := libBridge(t.TempDir(), url, lib, 60)
	ctx := context.Background()
	first, quit := context.WithCancel(ctx)
	gaveUp := make(chan error)
	go func() { gaveUp <- b.syncMirror(first, *b.st.Repos["lib"]) }()
	<-held
	synced := make(chan error)
	go func() { _, err := b.RepoSync(ctx, "lib", ""); synced <- err }()
	for waitersFor(b, "lib") < 2 {
		time.Sleep(time.Millisecond)
	}
	quit()
	if err := <-gaveUp; !errors.Is(err, context.Canceled) {
		t.Fatalf("the command that gave up got %v", err)
	}
	close(release)
	if err := <-synced; err != nil {
		t.Fatalf("the command still waiting got %v", err)
	}
	if downloads.Load() != 60 || mirrorHead(t, b) != lib.steps[59].Head {
		t.Fatalf("60 steps took %d downloads", downloads.Load())
	}
	if b.alarms != nil || b.repoChecks["lib"].Broken != nil {
		t.Fatalf("alarms %q, broken step %+v", b.alarms, b.repoChecks["lib"].Broken)
	}
}

// TestAStoppedRebuildBlamesNoStep checks that a rebuild stopped while git fetches a bundle, because every command
// waiting for it gave up, doesn't take the bundle for one that doesn't apply: no REPO alarm, no broken step for voters
// to reset, and the next command finishes the rebuild.
func TestAStoppedRebuildBlamesNoStep(t *testing.T) {
	lib := testLib(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	bin, flags := t.TempDir(), t.TempDir()
	started, release := filepath.Join(flags, "started"), filepath.Join(flags, "release")
	// The real git runs on the PATH without this one: macOS's /usr/bin/git hands off through xcrun, which looks git up
	// on PATH again and would find this one.
	t.Setenv("OAS_TEST_GIT_PATH", os.Getenv("PATH"))
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \" $* \" in *\" fetch \"*) [ -e \""+release+
		"\" ] || { : > \""+started+"\"; while [ ! -e \""+release+"\" ]; do sleep 0.02; done; } ;; esac\n"+
		"PATH=\"$OAS_TEST_GIT_PATH\" exec \""+real+"\" \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	url, _ := lib.serve(t, nil)
	b := libBridge(t.TempDir(), url, lib, 3)
	ctx, quit := context.WithCancel(context.Background())
	gaveUp := make(chan error)
	go func() { gaveUp <- b.syncMirror(ctx, *b.st.Repos["lib"]) }()
	for _, err := os.Stat(started); err != nil; _, err = os.Stat(started) {
		select {
		case err := <-gaveUp:
			t.Fatalf("the rebuild ended before it fetched a bundle: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	quit()
	err = <-gaveUp
	var broken *BrokenStep
	if errors.As(err, &broken) || b.alarms != nil || b.repoChecks["lib"].Broken != nil {
		t.Fatalf("a rebuild stopped mid-fetch: %v; alarms %q; broken step %+v", err, b.alarms,
			b.repoChecks["lib"].Broken)
	}
	os.WriteFile(release, nil, 0o644)
	if err := b.syncMirror(context.Background(), *b.st.Repos["lib"]); err != nil {
		t.Fatal(err)
	}
	if mirrorHead(t, b) != lib.steps[2].Head {
		t.Fatal("the next sync didn't finish the rebuild")
	}
}
