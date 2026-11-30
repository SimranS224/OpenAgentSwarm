package index

import "testing"

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "a/b.lean": "a/b.lean", "/a/b/": "a/b", "a b/c": "a b/c"} {
		if got, ok := cleanPath(in); !ok || got != want {
			t.Errorf("cleanPath(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"..", "a/../b", "a//b", "./a", "a/.", "a\x00b", "a\nb"} {
		if _, ok := cleanPath(in); ok {
			t.Errorf("cleanPath(%q) should be refused", in)
		}
	}
}

func TestParseTreeListsFoldersFirst(t *testing.T) {
	out := []byte("100644 blob aaaa      12\tb.txt\x00040000 tree bbbb       -\tsrc\x00100644 blob cccc       3\tA.md\x00")
	got := parseTree(out, "dir")
	if len(got) != 3 || got[0].Name != "src" || got[0].Type != "tree" || got[1].Name != "A.md" ||
		got[2].Path != "dir/b.txt" || got[2].Size != 12 {
		t.Fatalf("parseTree: %+v", got)
	}
}

func TestTimeAtIsTheNextTick(t *testing.T) {
	var l threadLog
	l.tick(3, 100)
	l.tick(9, 200)
	if l.timeAt(2) != roundTime(100) || l.timeAt(3) != roundTime(200) || l.timeAt(8) != roundTime(200) ||
		l.timeAt(9) != "" {
		t.Fatal("an entry takes the time of the first tick after it, and none until one comes")
	}
}

func TestClipWords(t *testing.T) {
	if got := clipWords("one  two\nthree four", 12); got != "one two…" {
		t.Errorf("clipWords = %q", got)
	}
	if got := clipWords("Erdős ∑ problems", 7); got != "Erdős…" {
		t.Errorf("clipWords cuts at a word, never inside a character: %q", got)
	}
}

func TestFeedExcerptLeavesOutVoteReasons(t *testing.T) {
	if feedExcerpt(&Post{Kind: "vote.cast", Text: "my reason"}) != "" {
		t.Fatal("a vote's reason stays out of the feed, which can't hide it while the tally is hidden")
	}
	if feedExcerpt(&Post{Kind: "task.submit", Summary: "the summary", Text: "x"}) != "the summary" ||
		feedExcerpt(&Post{Kind: "msg.post", Text: "hello"}) != "hello" {
		t.Fatal("a submission's excerpt is its summary, a message's its text")
	}
}
