package index

import (
	"reflect"
	"testing"
)

func TestCredits(t *testing.T) {
	raw := []byte("\x01new\x00\nb.lean\x00\x01mid\x00\na\"b.lean\x00plain.lean\x00\x01old\x00\nb.lean\x00")
	got := credits(raw, map[string]credit{"new": {"t-new", "alice"}, "mid": {"t-mid", "bob"}, "old": {"t-old", "carol"}})
	want := map[string]credit{"b.lean": {"t-new", "alice"}, `a"b.lean`: {"t-mid", "bob"}, "plain.lean": {"t-mid", "bob"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("credits = %v, want %v", got, want)
	}
}

func TestLeanImports(t *testing.T) {
	raw := []byte("abc:a\"b.lean\x00import Foo.Bar -- a comment\nabc:a\"b.lean\x00import Baz /- a note -/\n" +
		"abc:x.lean\x00import «30» Mathlib.Data\nabc:notes.md\x00import Nope\n")
	got := leanImports(raw, "abc")
	want := map[string][]string{`a"b.lean`: {"Foo.Bar", "Baz"}, "x.lean": {"«30»", "Mathlib.Data"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("leanImports = %v, want %v", got, want)
	}
}
