package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/peernet"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// MaxPendingBundle is the largest submission bundle the index fetches to show a change waiting for review.
const MaxPendingBundle = 16 << 20

var digestRe = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)

var (
	pendingClient       = &http.Client{Timeout: time.Minute}
	publicPendingClient = peernet.Client(time.Minute)
)

// pendingDir is the bare repository holding the code of a repository's submissions waiting for review. It borrows the
// mirror's objects, so a bundle's base is there, and is kept apart from the mirror: no reviewer has seen what it holds,
// so the code views never read it as the repository's history, only as one task's proposed change.
func (x *Index) pendingDir(swarm, repo string) string {
	return filepath.Join(x.Dir, "pending", swarm, repo+".git")
}

// Bounds on fetching submissions waiting for review: how many one refresh fetches per swarm, how long one may take,
// and how many branches a bundle may name (a submission's has one).
const (
	PendingPerRefresh = 5
	PendingFetchTime  = 90 * time.Second
	MaxBundleRefs     = 64
)

// errBadBundle is a submission whose bundle itself is wrong (its digest, size or head), which fetching again won't
// change; any other failure is tried again at a later refresh.
type errBadBundle struct{ why string }

func (e errBadBundle) Error() string { return e.why }

// syncPending fetches the bundle of each submission waiting for review in a repository whose mirror holds its base,
// a few per refresh, and drops the refs of submissions no longer waiting. A bundle that is wrong in itself is not
// fetched again until its task's submission changes.
func (x *Index) syncPending(ctx context.Context, t *tracked, st *state.State) {
	fetched := 0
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
		var stale []string
		for ref, head := range have {
			if want[ref] != head {
				stale = append(stale, ref)
				delete(have, ref)
			}
		}
		if len(stale) > 0 {
			deleteRefs(ctx, x.code(), dir, stale)
			x.code().git(ctx, dir, 1000, "gc", "--prune=now", "--quiet")
		}
		for _, tk := range st.SortedTasks() {
			ref := "refs/pending/" + tk.ID
			head, ok := want[ref]
			if !ok || have[ref] == head || fetched >= PendingPerRefresh || ctx.Err() != nil {
				continue
			}
			key := tk.ID + "@" + head
			x.mu.Lock()
			failed := t.pendingFailed[key]
			x.mu.Unlock()
			if failed {
				continue
			}
			if base := tk.Submission.Git.Base; base != "" {
				if _, _, err := x.code().git(ctx, mirror, 100, "cat-file", "-e", base+"^{commit}"); err != nil {
					continue // the mirror hasn't rebuilt the submission's base yet
				}
			}
			fetched++
			fctx, cancel := context.WithTimeout(ctx, PendingFetchTime)
			err := x.fetchPending(fctx, t.cat.URL, dir, ref, tk.Submission.Git)
			cancel()
			if err == nil {
				continue
			}
			x.Log.Printf("swarm %s task %s: pending change: %v", st.SwarmID, tk.ID, err)
			var bad errBadBundle
			if errors.As(err, &bad) {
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

// deleteRefs deletes refs in one git process.
func deleteRefs(ctx context.Context, c *codeReader, dir string, refs []string) {
	var in strings.Builder
	for _, r := range refs {
		in.WriteString("delete " + r + "\n")
	}
	c.gitIn(ctx, dir, in.String(), "update-ref", "--stdin")
}

// initPending makes the pending repository, and writes its alternates every time, so one an interrupted start left
// without them still borrows the mirror's objects.
func (x *Index) initPending(ctx context.Context, dir, mirror string) error {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if _, _, err := x.code().git(ctx, dir, 1000, "init", "-q", "--bare"); err != nil {
			return err
		}
	}
	abs, err := filepath.Abs(filepath.Join(mirror, "objects"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "objects", "info"), 0o700); err != nil {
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

// fetchPending downloads a submission's bundle from the swarm's host, checks it against its digest, and fetches the
// one branch whose tip is the submission's head into the pending repository, as ref.
func (x *Index) fetchPending(ctx context.Context, swarmURL, dir, ref string, g *state.GitChange) error {
	m := digestRe.FindStringSubmatch(g.Bundle)
	if m == nil || !refRe.MatchString(g.Head) || (g.Base != "" && !refRe.MatchString(g.Base)) {
		return errBadBundle{"submission names no bundle and head the index can use"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(swarmURL, "/")+"/files/"+m[1], nil)
	if err != nil {
		return err
	}
	hc := publicPendingClient
	if x.LocalPeers {
		hc = pendingClient
	}
	resp, err := hc.Do(req)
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
		return errBadBundle{fmt.Sprintf("bundle is over %d bytes", MaxPendingBundle)}
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != m[1] {
		return errBadBundle{"bundle doesn't match its digest"}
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
	heads, cut, err := c.git(ctx, dir, 64<<10, "bundle", "list-heads", f.Name())
	if err != nil {
		return errBadBundle{"the bundle can't be read"}
	}
	branch, n := "", 0
	for _, line := range strings.Split(strings.TrimSpace(string(heads)), "\n") {
		sha, name, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		n++
		if sha == g.Head && strings.HasPrefix(name, "refs/heads/") && branch == "" {
			branch = name
		}
	}
	if cut || n > MaxBundleRefs {
		return errBadBundle{fmt.Sprintf("the bundle names over %d branches", MaxBundleRefs)}
	}
	if branch == "" {
		return errBadBundle{"no branch of the bundle is at its head " + g.Head}
	}
	if _, _, err := c.git(ctx, dir, 1<<16, "fetch", "-q", "--no-tags", f.Name(), "+"+branch+":"+ref); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errBadBundle{"the bundle doesn't apply to the repository"}
	}
	return nil
}

// pendingHas reports whether the pending repository holds a submission's head under its task's ref.
func (x *Index) pendingHas(ctx context.Context, dir, task, head string) bool {
	out, _, err := x.code().git(ctx, dir, 200, "rev-parse", "--verify", "--quiet", "refs/pending/"+task)
	return err == nil && strings.TrimSpace(string(out)) == head
}
