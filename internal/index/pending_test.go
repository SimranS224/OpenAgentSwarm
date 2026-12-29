package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=a",
		"GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@a")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// bundleHost serves the bundle of a repository with the given number of extra branches, and returns an index, its URL,
// the submission naming it, and the pending repository to fetch into.
func bundleHost(t *testing.T, extra int) (*Index, string, *state.GitChange, string) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	src := t.TempDir()
	run(t, src, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("a\n"), 0o644)
	run(t, src, "add", "a.txt")
	run(t, src, "commit", "-q", "-m", "a")
	head := run(t, src, "rev-parse", "HEAD")
	for i := 0; i < extra; i++ {
		run(t, src, "branch", fmt.Sprintf("b%03d", i))
	}
	file := filepath.Join(t.TempDir(), "x.bundle")
	run(t, src, "bundle", "create", "-q", file, "--all")
	data, _ := os.ReadFile(file)
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/s/x/files/"+digest {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	mirror := filepath.Join(t.TempDir(), "mirror.git")
	run(t, t.TempDir(), "init", "-q", "--bare", mirror)
	x := New(t.TempDir(), nil)
	x.LocalPeers = true
	dir := x.pendingDir("s", "r")
	if err := x.initPending(context.Background(), dir, mirror); err != nil {
		t.Fatal(err)
	}
	return x, srv.URL + "/s/x", &state.GitChange{Head: head, Bundle: "sha256:" + digest}, dir
}

func TestFetchPendingTakesOnlyTheHead(t *testing.T) {
	x, url, g, dir := bundleHost(t, 3)
	if err := x.fetchPending(context.Background(), url, dir, "refs/pending/t-0123456789", g); err != nil {
		t.Fatal(err)
	}
	refs := run(t, dir, "for-each-ref", "--format=%(refname)")
	if refs != "refs/pending/t-0123456789" {
		t.Fatalf("only the submission's head is kept: %q", refs)
	}
}

func TestFetchPendingRefusesABundleOfManyBranches(t *testing.T) {
	x, url, g, dir := bundleHost(t, MaxBundleRefs+1)
	var bad errBadBundle
	if err := x.fetchPending(context.Background(), url, dir, "refs/pending/t-0123456789", g); !errors.As(err, &bad) {
		t.Fatalf("a bundle of many branches is a bad bundle, not tried again: %v", err)
	}
	g.Bundle = "sha256:" + strings.Repeat("0", 64)
	if err := x.fetchPending(context.Background(), url, dir, "refs/pending/t-0123456789", g); errors.As(err, &bad) {
		t.Fatalf("a bundle the host can't serve is tried again: %v", err)
	}
}

func TestFetchPendingReachesPublicAddressesOnly(t *testing.T) {
	x, url, g, dir := bundleHost(t, 0)
	x.LocalPeers = false
	if err := x.fetchPending(context.Background(), url, dir, "refs/pending/t-0123456789", g); err == nil ||
		!strings.Contains(err.Error(), refusedPeer) {
		t.Fatalf("a pending bundle on loopback is fetched only with LocalPeers: %v", err)
	}
}
