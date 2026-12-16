package index

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// gitQuote writes a path as git does where a record ends at a newline, with core.quotePath off (quote.c's
// quote_c_style): in double quotes, when it holds a quote, a backslash or a control character, each written with
// C's escape or three octal digits; as it is otherwise, other bytes raw.
func gitQuote(p string) string {
	letters := map[byte]byte{'\a': 'a', '\b': 'b', '\t': 't', '\n': 'n', '\v': 'v', '\f': 'f', '\r': 'r', '"': '"', '\\': '\\'}
	quote := false
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch l, ok := letters[c]; {
		case ok:
			b.WriteByte('\\')
			b.WriteByte(l)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
			continue
		}
		quote = true
	}
	if !quote {
		return p
	}
	return `"` + b.String() + `"`
}

// fuzzPaths are the paths a fuzzed input names: its NUL-separated parts, each once, as many as a test reads.
func fuzzPaths(data []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(string(data), "\x00") {
		if p != "" && !seen[p] && len(out) < 64 {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func hexID(i int) string { return fmt.Sprintf("%040x", i+1) }

// FuzzGitOutputs writes what git answers of a repository whose paths are the fuzzer's, as git writes it, and reads it
// back as the index does: every path comes back as it is, credited to its commit; and anything else git could be
// made to write reads without a panic.
func FuzzGitOutputs(f *testing.F) {
	for _, s := range []string{"a.lean\x00b.py", "a\nb.lean\x00\nlead.lean\x00\x01abc\x00q\"\xff.lean\x00b\\s\x00x\ty",
		"\x01" + hexID(1) + "\x00plain.lean", "sha:x\x00\n\x00\n\n", "import Foo\x00-- x.lean\x00«a».lean", "\x7f\x1b[0m.lean",
		"\"quoted\"\x00\\\x00\\\\"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		const sha = "0123456789abcdef0123456789abcdef01234567"
		for _, raw := range [][]byte{data, append([]byte(sha+":"), data...)} {
			parseLineCounts(raw, sha)
			leanImports(raw, sha)
			credits(raw, map[string]credit{hexID(0): {"t-1", "a"}})
			logNames(raw, func(string, string) {})
			parseTree(raw, "d")
			parseNumstat(raw)
			parseIncremental(raw)
		}
		paths := fuzzPaths(data)

		var grepC, grepI, numstat, tree bytes.Buffer
		wantCounts, wantImports := map[string]int{}, map[string][]string{}
		var wantStats []FileStat
		for i, p := range paths {
			fmt.Fprintf(&grepC, "%s:%s\x00%d\n", sha, p, i+1)
			wantCounts[p] = i + 1
			fmt.Fprintf(&grepI, "%s:%s\x00import M%d.N -- c\n", sha, p, i)
			if strings.HasSuffix(p, ".lean") {
				wantImports[p] = []string{fmt.Sprintf("M%d.N", i)}
			}
			if i%3 == 2 {
				fmt.Fprintf(&numstat, "-\t-\t%s\x00", p)
				wantStats = append(wantStats, FileStat{Path: p, Binary: true})
			} else {
				fmt.Fprintf(&numstat, "%d\t%d\t%s\x00", i, i*2, p)
				wantStats = append(wantStats, FileStat{Path: p, Added: i, Removed: i * 2})
			}
			kind, size := "blob", fmt.Sprint(i)
			if i%4 == 1 {
				kind, size = "tree", "-"
			}
			fmt.Fprintf(&tree, "%06o %s %s %7s\t%s\x00", map[string]int{"blob": 0o100644, "tree": 0o40000}[kind], kind,
				hexID(i), size, p)
		}
		if got := parseLineCounts(grepC.Bytes(), sha); !maps.Equal(got, wantCounts) {
			t.Fatalf("line counts %v, want %v", got, wantCounts)
		}
		if got := leanImports(grepI.Bytes(), sha); !reflect.DeepEqual(got, wantImports) {
			t.Fatalf("imports %q, want %q", got, wantImports)
		}
		if got := parseNumstat(numstat.Bytes()); !reflect.DeepEqual(got, append([]FileStat{}, wantStats...)) {
			t.Fatalf("numstat %+v, want %+v", got, wantStats)
		}
		entries := parseTree(tree.Bytes(), "d")
		if len(entries) != len(paths) {
			t.Fatalf("%d entries of %d paths", len(entries), len(paths))
		}
		for _, e := range entries {
			if !slices.Contains(paths, e.Name) || e.Path != "d/"+e.Name {
				t.Fatalf("an entry %+v of %q", e, paths)
			}
		}

		// Four commits newest first, each changing every fourth path: the newest a step's head, the next none's, so
		// its paths are the newest step's, then an empty one that is a step's head, then one more.
		var log bytes.Buffer
		byHead := map[string]credit{hexID(0): {"t-0", "a"}, hexID(2): {"t-2", "c"}, hexID(3): {"t-3", "d"}}
		wantCredits, wantTouched := map[string]credit{}, map[string]bool{}
		for c := range 4 {
			fmt.Fprintf(&log, "\x00%s\x00", hexID(c))
			first := true
			for i, p := range paths {
				if i%4 != c || c == 2 {
					continue
				}
				if first {
					log.WriteByte('\n')
					first = false
				}
				fmt.Fprintf(&log, "%s\x00", p)
				wantTouched[p] = true
				wantCredits[p] = map[int]credit{0: byHead[hexID(0)], 1: byHead[hexID(0)], 3: byHead[hexID(3)]}[c]
			}
		}
		if got := credits(log.Bytes(), byHead); !maps.Equal(got, wantCredits) {
			t.Fatalf("credits %q, want %q", got, wantCredits)
		}
		touched := map[string]bool{}
		logNames(log.Bytes(), func(_, p string) {
			if p != "" {
				touched[p] = true
			}
		})
		if !maps.Equal(touched, wantTouched) {
			t.Fatalf("touched %v, want %v", touched, wantTouched)
		}

		// git blame --incremental of a file whose lines came from commits, each when the file had one of the paths.
		var blame bytes.Buffer
		line := 1
		for i, p := range paths {
			n := i%3 + 1
			fmt.Fprintf(&blame, "%s %d %d %d\n", hexID(i), line, line, n)
			fmt.Fprintf(&blame, "author %s\nsummary %s\n", strings.ReplaceAll(p, "\n", " "), strings.ReplaceAll(p, "\n", " "))
			if i > 0 {
				fmt.Fprintf(&blame, "previous %s %s\n", hexID(i-1), gitQuote(paths[i-1]))
			}
			fmt.Fprintf(&blame, "filename %s\n", gitQuote(p))
			line += n
		}
		runs, shas, names := parseIncremental(blame.Bytes())
		if len(shas) != len(paths) || len(runs) != len(paths) {
			t.Fatalf("%d runs of %d commits for %d paths", len(runs), len(shas), len(paths))
		}
		for i, p := range paths {
			if shas[i] != hexID(i) || names[hexID(i)] != p || runs[i][2] != i {
				t.Fatalf("commit %d: %s named %q, want %q", i, shas[i], names[hexID(i)], p)
			}
		}
	})
}

// FuzzParseIncremental reads anything as git blame --incremental: runs in order of their first line, each of some
// lines and naming a commit it lists.
func FuzzParseIncremental(f *testing.F) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 64)
	f.Add([]byte(a + " 1 3 2\nauthor x\nsummary s\nfilename \"q\\\"x.lean\"\n" + b + " 1 1 2\nsummary t\nprevious " + a +
		" f\nfilename f\n" + a + " 3 5 1\nfilename \"q\\\"x.lean\"\n"))
	f.Add([]byte(a + " 1 9223372036854775807 9223372036854775807\n" + a + " 1 1 1\nfilename \"\\377\\\"\n"))
	f.Fuzz(func(t *testing.T, out []byte) {
		runs, shas, _ := parseIncremental(out)
		for k, r := range runs {
			if len(r) != 3 || r[0] < 1 || r[1] < 1 || r[2] < 0 || r[2] >= len(shas) || (k > 0 && runs[k-1][0] > r[0]) {
				t.Fatalf("runs %v of %d commits", runs, len(shas))
			}
		}
	})
}

// FuzzUnquote reads back every path as git quotes it.
func FuzzUnquote(f *testing.F) {
	for _, p := range []string{"plain.lean", `q"uote`, `back\slash`, "tab\there", "new\nline", "\x01\x7f\xff", "ünï cødé",
		`"`, `\`, `"x"`, `\"`, "\\101"} {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if got := unquoteC(gitQuote(p)); got != p {
			t.Fatalf("%q quoted as %q reads back as %q", p, gitQuote(p), got)
		}
		unquoteC(p)
	})
}

// hostilePaths are paths a member can get into a repository though no file system of theirs need hold them: a
// newline, \x01 and the id of a step's head, a leading newline, bytes that aren't UTF-8 beside a quote, a tab, a
// backslash, and plain ones.
func hostilePaths(stepHead string) []string {
	return []string{"plain.lean", "a\nb.lean", "\x01" + stepHead, "\nlead.lean", "q\"\xff.lean", "tab\there.lean",
		`back\slash.lean`, "dir/Ünï.lean"}
}

// commitPaths commits files at the given paths through git's index alone, as a bundle can carry them, and answers
// the commit.
func commitPaths(t *testing.T, dir, msg string, files map[string]string) string {
	t.Helper()
	for p, text := range files {
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(text)
		oid, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if text == "" {
			run(t, dir, "update-index", "--force-remove", "--", p)
			continue
		}
		run(t, dir, "update-index", "--add", "--cacheinfo", "100644,"+strings.TrimSpace(string(oid))+","+p)
	}
	run(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return run(t, dir, "rev-parse", "HEAD")
}

// TestGitOutputsKeepHostilePaths reads a repository whose paths hold newlines, \x01 with a step's head after it,
// quotes and bytes that aren't UTF-8 through real git, as the map, the owners count, blame and the file views read
// it: each path comes back as it is, its lines and imports its own, credited to its own step.
func TestGitOutputsKeepHostilePaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	base := commitPaths(t, dir, "seed", map[string]string{"seed.lean": "import Seed\n"})
	text := func(i int) string { return fmt.Sprintf("import M%d.N\n%s", i, strings.Repeat("x\n", i)) }
	files := map[string]string{}
	for i, p := range hostilePaths(base) {
		files[p] = text(i)
	}
	h1 := commitPaths(t, dir, "hostile", files)
	h2 := commitPaths(t, dir, "plain", map[string]string{"later.lean": "y\n"})
	mirror := filepath.Join(dir, ".git")
	byHead := map[string]credit{base: {"t-seed", "s"}, h1: {"t-1", "a"}, h2: {"t-2", "b"}}

	c := newCodeReader()
	ctx := context.Background()
	counts, err := c.lineCounts(ctx, mirror, h2)
	if err != nil {
		t.Fatal(err)
	}
	logRaw, _, err := c.git(ctx, mirror, maxMapLog, "log", "-z", "--first-parent", logFormat, "--name-only", h2)
	if err != nil {
		t.Fatal(err)
	}
	cr := credits(logRaw, byHead)
	imports, _, err := c.git(ctx, mirror, maxMapImports, "grep", "-z", "-I", "--no-color", "-E", "-e",
		`^import[[:space:]]+[A-Za-z0-9_.'«]+`, h2)
	if err != nil {
		t.Fatal(err)
	}
	mods := leanImports(imports, h2)
	touchedRaw, _, err := c.git(ctx, mirror, 1<<20, "log", "-z", logFormat, "--name-only", "--no-renames", base+".."+h2)
	if err != nil {
		t.Fatal(err)
	}
	touched := map[string]bool{}
	logNames(touchedRaw, func(_, p string) {
		if p != "" {
			touched[p] = true
		}
	})
	diff, err := c.numstat(ctx, mirror, base, h1)
	if err != nil {
		t.Fatal(err)
	}
	stats := map[string]FileStat{}
	for _, s := range diff {
		stats[s.Path] = s
	}
	for i, p := range hostilePaths(base) {
		if counts[p] != i+1 {
			t.Errorf("%q: %d lines, want %d", p, counts[p], i+1)
		}
		if cr[p] != byHead[h1] || !touched[p] || stats[p].Added != i+1 {
			t.Errorf("%q: credited %v, touched %v, %+v", p, cr[p], touched[p], stats[p])
		}
		if want := fmt.Sprintf("M%d.N", i); strings.HasSuffix(p, ".lean") && !slices.Equal(mods[p], []string{want}) {
			t.Errorf("%q imports %q, want %s", p, mods[p], want)
		}
	}
	if len(counts) != len(hostilePaths(base))+2 || cr["seed.lean"] != byHead[base] || cr["later.lean"] != byHead[h2] ||
		len(touched) != len(hostilePaths(base))+1 {
		t.Errorf("counts %v, credits %v, touched %v", counts, cr, touched)
	}

	// Blame of a file renamed from a path with a quote and a byte that isn't UTF-8 names that path at the first commit.
	old := "q\"\xff.lean"
	h3 := commitPaths(t, dir, "rename", map[string]string{old: "", "moved.lean": text(4) + "z\n"})
	b, err := (&Index{}).blameIn(ctx, "s", mirror, "lib", h3, h3, "moved.lean", nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, co := range b.Commits {
		names = append(names, co.Path)
	}
	if !slices.Contains(names, old) {
		t.Errorf("blame names %q, want %q among them", names, old)
	}
	if fe := parseTree([]byte(run(t, dir, "ls-tree", "-z", "-l", h1)+"\x00"), ""); len(fe) != len(hostilePaths(base))+1 {
		t.Errorf("the tree lists %d entries: %+v", len(fe), fe)
	}
}

// FuzzPaths reads any path as the code views and the search take one: a path they take has no empty, . or .. part,
// no NUL or newline, reads the same a second time, and is what was asked without its outer slashes.
func FuzzPaths(f *testing.F) {
	for _, p := range []string{"", "/", "a/b.lean", "/a/b/", "a//b", "./a", "a/..", "..", "a\x00b", "a\nb", "ünï/файл",
		strings.Repeat("a/", 600), "\xff/\xfe", ". /. .", "a/./b", "%2e%2e/x"} {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p string) {
		c, ok := cleanPath(p)
		trimmed := strings.Trim(p, "/")
		if !ok {
			if c != "" {
				t.Fatalf("%q refused as %q", p, c)
			}
			bad := len(trimmed) > 1024 || strings.ContainsAny(trimmed, "\x00\n")
			for _, part := range strings.Split(trimmed, "/") {
				bad = bad || part == "" || part == "." || part == ".."
			}
			if !bad {
				t.Fatalf("%q refused", p)
			}
			return
		}
		if c != trimmed || strings.ContainsAny(c, "\x00\n") || len(c) > 1024 {
			t.Fatalf("%q taken as %q", p, c)
		}
		for _, part := range strings.Split(c, "/") {
			if c != "" && (part == "" || part == "." || part == "..") {
				t.Fatalf("%q taken as %q, with a part %q", p, c, part)
			}
		}
		if again, ok := cleanPath(c); !ok || again != c {
			t.Fatalf("%q taken as %q, then %q %v", p, c, again, ok)
		}
		if ip, err := cleanIntelPath(p); (err == nil) != (c != "") || (err == nil && ip != c) {
			t.Fatalf("%q: the code views take %q %v", p, ip, err)
		}
	})
}

// FuzzSince replays what a stream's client missed: only events after the one it last saw, at most n, in order, and
// a gap exactly when it missed more than it is sent.
func FuzzSince(f *testing.F) {
	f.Add(int64(10), int64(5), int64(3), 4, uint8(20))
	f.Add(int64(0), int64(-1), int64(1<<62), 200, uint8(3))
	f.Fuzz(func(t *testing.T, first, after, droppedTo int64, n int, count uint8) {
		if n < 1 || n > 1000 || droppedTo < 0 || after < -1 || first < droppedTo || first > 1<<62 {
			return
		}
		var events []Event
		for i := range int64(count) {
			events = append(events, Event{Index: first + 2*i})
		}
		out, gap := since(events, droppedTo, after, n)
		missed := 0
		for _, e := range events {
			if e.Index > after {
				missed++
			}
		}
		if len(out) != min(missed, n) {
			t.Fatalf("%d sent of %d missed, at most %d", len(out), missed, n)
		}
		for i, e := range out {
			if e.Index <= after || (i > 0 && out[i-1].Index >= e.Index) {
				t.Fatalf("events %v after %d", out, after)
			}
		}
		// Every event before droppedTo is gone: the client missed one it isn't sent when any lies between.
		lost := after < droppedTo-1
		if gap != (lost || missed > n) {
			t.Fatalf("after %d, dropped to %d, %d missed of %d sent: gap %v", after, droppedTo, missed, len(out), gap)
		}
	})
}
