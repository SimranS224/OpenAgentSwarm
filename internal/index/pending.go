package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// MaxPendingBundle is the largest submission bundle the index fetches to show a change waiting for review.
const MaxPendingBundle = 16 << 20

var digestRe = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)

var pendingClient = &http.Client{Timeout: time.Minute}

// pendingDir is the bare repository holding the code of a repository's submissions waiting for review. It borrows the
// mirror's objects, so a bundle's base is there, and is kept apart from the mirror: no reviewer has seen what it holds,
// so the code views never read it as the repository's history, only as one task's proposed change.
func (x *Index) pendingDir(swarm, repo string) string {
	return filepath.Join(x.Dir, "pending", swarm, repo+".git")
}

// syncPending fetches the bundle of every submission waiting for review in a repository whose mirror holds its base,
// and drops the refs of submissions no longer waiting. A bundle that fails is tried again only once its task's
// submission changes.
func (x *Index) syncPending(ctx context.Context, t *tracked, st *state.State) {
	for name := range st.Repos {
		mirror := filepath.Join(t.b.Dir, "repos", name+".git")
		dir := x.pendingDir(st.SwarmID, name)
		want := map[string]string{} // ref to head
		for _, tk := range st.SortedTasks() {
			if tk.Repo != name || tk.Status != "submitted" || tk.Submission == nil || tk.Submission.Git == nil {
				continue
			}
			want["refs/pending/"+tk.ID] = tk.Submission.Git.Head
		}
		if len(want) == 0 {
			if _, err := os.Stat(dir); err == nil {
				os.RemoveAll(dir) // nothing waits: start clean next time
			}
			continue
		}
		if err := x.initPending(ctx, dir, mirror); err != nil {
			x.Log.Printf("swarm %s repository %s: pending copy: %v", st.SwarmID, name, err)
			continue
		}
		have := x.pendingRefs(ctx, dir)
		dropped := false
		for ref := range have {
			if _, ok := want[ref]; !ok || want[ref] != have[ref] {
				x.code().git(ctx, dir, 100, "update-ref", "-d", ref)
				delete(have, ref)
				dropped = true
			}
		}
		if dropped {
			x.code().git(ctx, dir, 1000, "gc", "--prune=now", "--quiet")
		}
		for _, tk := range st.SortedTasks() {
			ref := "refs/pending/" + tk.ID
			head, ok := want[ref]
			if !ok || have[ref] == head {
				continue
			}
			key := tk.ID + "@" + head
			x.mu.Lock()
			failed := t.pendingFailed[key]
			x.mu.Unlock()
			if failed {
				continue
			}
			if err := x.fetchPending(ctx, t.cat.URL, dir, ref, tk.Submission.Git); err != nil {
				x.Log.Printf("swarm %s task %s: pending change: %v", st.SwarmID, tk.ID, err)
				x.mu.Lock()
				if t.pendingFailed == nil {
					t.pendingFailed = map[string]bool{}
				}
				t.pendingFailed[key] = true
				x.mu.Unlock()
			}
		}
	}
}

func (x *Index) initPending(ctx context.Context, dir, mirror string) error {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, _, err := x.code().git(ctx, dir, 1000, "init", "-q", "--bare"); err != nil {
		return err
	}
	abs, err := filepath.Abs(filepath.Join(mirror, "objects"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "objects", "info", "alternates"), []byte(abs+"\n"), 0o600)
}

func (x *Index) pendingRefs(ctx context.Context, dir string) map[string]string {
	out, _, _ := x.code().git(ctx, dir, 1<<20, "for-each-ref", "--format=%(refname) %(objectname)", "refs/pending/")
	refs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if ref, sha, ok := strings.Cut(line, " "); ok && strings.Count(ref, "/") == 2 {
			refs[ref] = sha
		}
	}
	return refs
}

// fetchPending downloads a submission's bundle from the swarm's host, checks it against its digest, and fetches it into
// the pending repository under ref, which names the submission's head once it is there.
func (x *Index) fetchPending(ctx context.Context, swarmURL, dir, ref string, g *state.GitChange) error {
	m := digestRe.FindStringSubmatch(g.Bundle)
	if m == nil || !refRe.MatchString(g.Head) || (g.Base != "" && !refRe.MatchString(g.Base)) {
		return fmt.Errorf("submission names no bundle and head the index can use")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(swarmURL, "/")+"/files/"+m[1], nil)
	if err != nil {
		return err
	}
	resp, err := pendingClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bundle: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxPendingBundle+1))
	if err != nil {
		return err
	}
	if len(data) > MaxPendingBundle {
		return fmt.Errorf("bundle is over %d bytes", MaxPendingBundle)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != m[1] {
		return fmt.Errorf("bundle doesn't match its digest")
	}
	f, err := os.CreateTemp(filepath.Dir(dir), "bundle-*.bundle")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	f.Close()
	c := x.code()
	incoming := "refs/incoming/" + strings.TrimPrefix(ref, "refs/pending/")
	defer func() {
		out, _, _ := c.git(context.Background(), dir, 1<<20, "for-each-ref", "--format=%(refname)", incoming+"/")
		for _, r := range strings.Fields(string(out)) {
			c.git(context.Background(), dir, 100, "update-ref", "-d", r) // keep only the head the submission names
		}
	}()
	if _, _, err := c.git(ctx, dir, 1<<16, "fetch", "-q", "--no-tags", f.Name(), "+refs/heads/*:"+incoming+"/*"); err != nil {
		return fmt.Errorf("the bundle doesn't apply to the repository")
	}
	if _, _, err := c.git(ctx, dir, 100, "cat-file", "-e", g.Head+"^{commit}"); err != nil {
		return fmt.Errorf("the bundle doesn't hold its head %s", g.Head)
	}
	if _, _, err := c.git(ctx, dir, 100, "update-ref", ref, g.Head); err != nil {
		return err
	}
	return nil
}

// pendingHas reports whether the pending repository holds a submission's head under its task's ref.
func (x *Index) pendingHas(ctx context.Context, dir, task, head string) bool {
	out, _, err := x.code().git(ctx, dir, 200, "rev-parse", "--verify", "--quiet", "refs/pending/"+task)
	return err == nil && strings.TrimSpace(string(out)) == head
}
