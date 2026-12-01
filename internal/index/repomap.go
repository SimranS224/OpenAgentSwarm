package index

import (
	"bytes"
	"context"
	"strconv"
	"strings"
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

// Map reads a repository's reviewed head as a RepoMap.
func (x *Index) Map(ctx context.Context, id, repo string) (RepoMap, error) {
	r, ok := x.repo(id, repo)
	if !ok {
		return RepoMap{}, ErrNotFound
	}
	c := x.code()
	sha, err := c.resolve(ctx, r, "")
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
	// commits after a step's head and before the next one belong to that step.
	st := x.state(id)
	type credit struct{ task, author string }
	byHead := map[string]credit{}
	if st != nil {
		if rr := st.Repos[repo]; rr != nil {
			for _, s := range rr.Steps {
				cr := credit{task: s.Task}
				if tk := st.Tasks[s.Task]; tk != nil && tk.Submission != nil {
					cr.author = tk.Submission.By
				}
				byHead[s.Head] = cr
			}
		}
	}
	logRaw, _, err := c.git(ctx, r.mirror, maxMapLog, "log", "--first-parent", "-n", strconv.Itoa(MaxMapCommits),
		"--format=%x01%H", "--name-only", sha)
	if err != nil {
		return RepoMap{}, err
	}
	var cur credit
	left := len(out.Files)
	for _, line := range strings.Split(string(logRaw), "\n") {
		if left == 0 {
			break
		}
		if strings.HasPrefix(line, "\x01") {
			if cr, ok := byHead[strings.TrimSpace(line[1:])]; ok {
				cur = cr
			}
			continue
		}
		if i, ok := at[line]; ok && out.Files[i].Task == "" && cur.task != "" {
			out.Files[i].Task, out.Files[i].Author = cur.task, cur.author
			left--
		}
	}

	// The modules each Lean file imports, from its import lines.
	// git grep answers 1 when no line matches, which leaves the map without imports.
	imports, _, gerr := c.git(ctx, r.mirror, maxMapImports, "grep", "-I", "--no-color", "-E", "-e",
		`^import[[:space:]]+[A-Za-z0-9_.']+`, sha)
	if gerr == nil || len(imports) > 0 {
		prefix := []byte(sha + ":")
		for _, line := range bytes.Split(imports, []byte("\n")) {
			line = bytes.TrimPrefix(line, prefix)
			path, rest, ok := strings.Cut(string(line), ":import")
			if !ok || !strings.HasSuffix(path, ".lean") {
				continue
			}
			i, ok := at[path]
			if !ok || len(out.Files[i].Imports) >= 64 {
				continue
			}
			for _, m := range strings.Fields(rest) {
				out.Files[i].Imports = append(out.Files[i].Imports, clip(m, 120))
			}
		}
	}
	c.put(key, out)
	return out, nil
}
