package index

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Bounds on a repository's map.
const (
	MaxMapCommits = 3000    // first-parent commits walked to credit each file
	maxMapLog     = 8 << 20 // bytes of that walk
	maxMapImports = 2 << 20 // bytes of import lines read
)

// RepoMap is every file of a repository's reviewed head with its size, the accepted change that last touched it,
// and, for a Lean file, the modules it imports: what the site draws as the code's map and its import graph.
type RepoMap struct {
	Head      string    `json:"head"`
	Files     []MapFile `json:"files"`
	Truncated bool      `json:"truncated,omitempty"`
}

// MapFile is one file of a RepoMap.
type MapFile struct {
	Path    string   `json:"path"`
	Size    int64    `json:"size"`
	Task    string   `json:"task,omitempty"`
	Author  string   `json:"author,omitempty"`
	Imports []string `json:"imports,omitempty"`
}

// Map reads a repository at a commit an accepted change holds, its reviewed head when ref is empty, as a RepoMap.
func (x *Index) Map(ctx context.Context, id, repo, ref string) (RepoMap, error) {
	r, ok := x.repo(id, repo)
	if !ok {
		return RepoMap{}, ErrNotFound
	}
	c := x.code()
	sha, err := c.resolve(ctx, r, ref)
	if err != nil || sha == "" {
		return RepoMap{Files: []MapFile{}}, err
	}
	key := "map\x00" + r.mirror + "\x00" + sha
	var out RepoMap
	if c.get(key, &out) {
		return out, nil
	}
	out = RepoMap{Head: sha, Files: []MapFile{}}

	raw, over, err := c.git(ctx, r.mirror, 4<<20, "ls-tree", "-r", "-l", "-z", sha)
	if err != nil {
		return RepoMap{}, err
	}
	out.Truncated = over
	at := map[string]int{}
	for _, e := range strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00") {
		meta, path, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta) // mode type object size
		if len(f) != 4 || f[1] != "blob" {
			continue
		}
		if len(out.Files) >= MaxPaths {
			out.Truncated = true
			break
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		at[path] = len(out.Files)
		out.Files = append(out.Files, MapFile{Path: path, Size: size})
	}

	// Credit each file to the accepted change that last touched it. On the first-parent line, newest first, the
	// commits after a step's head and before the next one belong to that step. A map at an older commit may stand on
	// a change a reset dropped later.
	st := x.state(id)
	byHead := map[string]credit{}
	if st != nil {
		if rr := st.Repos[repo]; rr != nil {
			steps := append([]state.RepoStep{}, rr.Steps...)
			for _, reset := range rr.Resets {
				steps = append(steps, reset.Dropped...)
			}
			for _, s := range steps {
				cr := credit{task: s.Task}
				if tk := st.Tasks[s.Task]; tk != nil && tk.Submission != nil {
					cr.author = tk.Submission.By
				}
				byHead[s.Head] = cr
			}
		}
	}
	// -z keeps names raw: without it git quotes a path holding a quote, backslash or control character.
	logRaw, _, err := c.git(ctx, r.mirror, maxMapLog, "log", "-z", "--first-parent", "-n", strconv.Itoa(MaxMapCommits),
		"--format=%x01%H", "--name-only", sha)
	if err != nil {
		return RepoMap{}, err
	}
	for path, cr := range credits(logRaw, byHead) {
		if i, ok := at[path]; ok {
			out.Files[i].Task, out.Files[i].Author = cr.task, cr.author
		}
	}

	// The modules each Lean file imports, from its import lines.
	// git grep answers 1 when no line matches, which leaves the map without imports.
	imports, _, gerr := c.git(ctx, r.mirror, maxMapImports, "grep", "-z", "-I", "--no-color", "-E", "-e",
		`^import[[:space:]]+[A-Za-z0-9_.'«]+`, sha)
	if gerr == nil || len(imports) > 0 {
		for path, mods := range leanImports(imports, sha) {
			if i, ok := at[path]; ok {
				out.Files[i].Imports = mods
			}
		}
	}
	c.put(key, out)
	return out, nil
}

// Slim is the map without each Lean file's imports: what a view that draws only sizes and authors reads, as the
// site's growing map does at dozens of past commits.
func (m RepoMap) Slim() RepoMap {
	files := make([]MapFile, len(m.Files))
	for i, f := range m.Files {
		files[i] = MapFile{Path: f.Path, Size: f.Size, Task: f.Task, Author: f.Author}
	}
	m.Files = files
	return m
}

type credit struct{ task, author string }

// credits reads `git log -z --first-parent --format=%x01%H --name-only`: on that line, newest first, the commits
// after a step's head and before the next one belong to that step, so a path's first mention names the step that
// last touched it.
func credits(raw []byte, byHead map[string]credit) map[string]credit {
	out := map[string]credit{}
	var cur credit
	for _, tok := range strings.Split(string(raw), "\x00") {
		tok = strings.TrimPrefix(tok, "\n")
		if strings.HasPrefix(tok, "\x01") {
			if cr, ok := byHead[tok[1:]]; ok {
				cur = cr
			}
			continue
		}
		if _, seen := out[tok]; !seen && tok != "" && cur.task != "" {
			out[tok] = cur
		}
	}
	return out
}

// leanImports reads `git grep -z` of import lines at a commit: each Lean file's modules, at most 64, without a
// comment that follows them on the line.
func leanImports(raw []byte, sha string) map[string][]string {
	out := map[string][]string{}
	prefix := []byte(sha + ":")
	for _, line := range bytes.Split(raw, []byte("\n")) {
		name, text, ok := bytes.Cut(bytes.TrimPrefix(line, prefix), []byte("\x00"))
		path := string(name)
		rest, isImport := strings.CutPrefix(string(text), "import")
		if !ok || !isImport || !strings.HasSuffix(path, ".lean") {
			continue
		}
		for _, cut := range []string{"--", "/-"} {
			if k := strings.Index(rest, cut); k >= 0 {
				rest = rest[:k]
			}
		}
		for _, m := range strings.Fields(rest) {
			if len(out[path]) < 64 {
				out[path] = append(out[path], clip(m, 120))
			}
		}
	}
	return out
}
