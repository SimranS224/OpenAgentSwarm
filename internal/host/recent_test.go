package host

import (
	"fmt"
	"testing"
)

// TestRecentEntriesKeepsTheNewest checks that the window holds the newest recentCap entries in order, drops older
// ones, and starts over when an entry isn't the next one.
func TestRecentEntriesKeepsTheNewest(t *testing.T) {
	var r recentEntries
	n := int64(recentCap + 10)
	for i := int64(0); i < n; i++ {
		r.put(i, []byte(fmt.Sprint(i)))
	}
	if _, ok := r.get(9); ok {
		t.Fatal("kept an entry older than the window")
	}
	for _, i := range []int64{10, n / 2, n - 1} {
		if got, ok := r.get(i); !ok || string(got) != fmt.Sprint(i) {
			t.Fatalf("entry %d: %q %v", i, got, ok)
		}
	}
	if _, ok := r.get(n); ok {
		t.Fatal("served an entry not yet logged")
	}
	r.put(n+5, []byte("x"))
	if _, ok := r.get(n - 1); ok {
		t.Fatal("kept entries across a gap")
	}
	if got, ok := r.get(n + 5); !ok || string(got) != "x" {
		t.Fatalf("after a gap: %q %v", got, ok)
	}
}

// TestRecentEntriesStaysUnderItsBytes checks that large entries push old ones out before the count does.
func TestRecentEntriesStaysUnderItsBytes(t *testing.T) {
	var r recentEntries
	big := make([]byte, recentBytes/4+1)
	for i := int64(0); i < 10; i++ {
		r.put(i, big)
	}
	if r.bytes > recentBytes || len(r.msgs) != 3 {
		t.Fatalf("%d entries, %d bytes", len(r.msgs), r.bytes)
	}
	if _, ok := r.get(9); !ok {
		t.Fatal("dropped the newest entry")
	}
}
