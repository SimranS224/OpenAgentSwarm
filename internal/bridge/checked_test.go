package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
)

// TestARestartTakesCheckedTicksAsChecked checks that a bridge that applied a log whole opens again on the state it had
// without checking the older ticks, that a log changed since has nothing taken as checked, and that an entry the rules
// refuse has the bridge check everything and raise its alarm once.
func TestARestartTakesCheckedTicksAsChecked(t *testing.T) {
	r := newFastRig(t, 1500, nil)
	b := r.bridge("member", "off")
	if err := b.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	dir, n, root := b.Dir, b.EntryCount(), b.st.Root()
	entries, checked := filepath.Join(dir, "entries.jsonl"), filepath.Join(dir, checkedFile)
	if skip := ticksChecked(dir); skip == 0 {
		t.Fatalf("after catching up on %d entries the bridge wrote nothing of what it checked", n)
	}
	reopen := func() *Bridge {
		t.Helper()
		b, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.Close() })
		return b
	}
	b.Close()
	for range 2 {
		b = reopen()
		if b.st.Root() != root || b.EntryCount() != n || len(b.openAlarmsLocked()) != 0 {
			t.Fatalf("opened again with %d entries at %s, had %d at %s; alarms %v", b.EntryCount(), b.st.Root(), n, root,
				b.openAlarmsLocked())
		}
		if b.TicksChecked(n) == 0 {
			t.Fatal("opened again, the bridge vouches for no ticks to a host taking the swarm over")
		}
		b.Close()
	}
	if skip := ticksChecked(dir); skip < n/3 || skip >= n { // a tick is logged every 100 entries
		t.Fatalf("a start would take the ticks of the first %d of %d entries as checked", skip, n)
	}

	raw, err := os.ReadFile(entries)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte("\n"))
	short := bytes.Join(lines[:n-1], nil)
	if err := os.WriteFile(entries, short, 0o600); err != nil {
		t.Fatal(err)
	}
	if skip := ticksChecked(dir); skip != 0 {
		t.Fatalf("a log shorter than the one checked has the ticks of %d entries taken as checked", skip)
	}

	// The host's log goes on with a message it logged before.
	var again host.Entry
	if err := json.Unmarshal(lines[n/2], &again); err != nil {
		t.Fatal(err)
	}
	again.Index = n
	line, err := json.Marshal(again)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entries, append(bytes.Clone(raw), append(line, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	if ticksChecked(dir) == 0 {
		t.Fatal("the entries checked before aren't taken as checked once one more is logged")
	}
	b = reopen()
	if b.EntryCount() != n+1 || !b.refused[n] || len(b.refused) != 1 || len(b.openAlarmsLocked()) != 1 {
		t.Fatalf("opened with %d entries, refused %v, alarms %v; want %d, entry %d and one alarm", b.EntryCount(), b.refused,
			b.openAlarmsLocked(), n+1, n)
	}
	if _, err := os.Stat(checked); !os.IsNotExist(err) {
		t.Fatalf("the bridge says the rules took every entry of a log with one they refuse: %v", err)
	}
	if b.TicksChecked(n+1) != 0 {
		t.Fatal("a bridge whose log holds a refused entry vouches for its ticks")
	}
}
