package bridge

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/durable"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// checkedLog is a membership's checked.json: this bridge applied the log's first entries, whose root is root, itself,
// and the rules refused none. Its next start then takes their ticks as checked, as a host's does (internal/host's
// checked.go says why that is safe, and why the latest ticks are still checked).
type checkedLog struct {
	Entries int64  `json:"entries"`
	Root    string `json:"root"`
}

const (
	checkedFile = "checked.json"
	// checkedEvery is how many entries a bridge applies before it writes the file again.
	checkedEvery = 1024
)

// loadChecked replays entries.jsonl when the bridge opens, taking the ticks checked.json covers as checked. ok is false
// if the rules then refused an entry: the file is gone, and the bridge is to be opened afresh, which checks everything
// and raises the alarms this replay kept back.
func (b *Bridge) loadChecked() (ok bool, err error) {
	start := time.Now()
	skip := ticksChecked(b.Dir)
	b.mu.Lock()
	b.trial = skip > 0
	b.st.TicksChecked(skip)
	b.mu.Unlock()
	err = b.loadEntriesFrom(-1, skip)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trial = false
	if b.diverged {
		b.log.Printf("entries.jsonl doesn't replay as it did when this bridge checked it; checking every tick")
		return false, os.Remove(filepath.Join(b.Dir, checkedFile))
	}
	if n := b.entries.len(); n > 0 {
		b.log.Printf("replayed %d entries in %s, taking the ticks of the first %d as checked before", n,
			time.Since(start).Round(time.Millisecond), skip)
	}
	b.saveCheckedLocked()
	return true, err
}

// saveCheckedLocked writes checked.json if this bridge applied every entry it holds and the rules refused none. Without
// the file a start only takes longer, so a failure is logged and tried again some entries later. Call with b.mu held.
func (b *Bridge) saveCheckedLocked() {
	n := b.entries.len()
	b.checked = n
	if n == 0 || b.readOnly || b.fast != nil || b.frozen != nil || len(b.refused) > 0 || b.entries.stored() != n {
		return
	}
	root, err := b.tree.Root(n)
	if err == nil {
		raw, _ := json.Marshal(checkedLog{n, base64.StdEncoding.EncodeToString(root[:])})
		err = durable.WriteFile(filepath.Join(b.Dir, checkedFile), raw, 0o600)
	}
	if err != nil {
		b.log.Printf("%s: %v", checkedFile, err)
	}
}

// ticksChecked is how many of the first entries of a membership's entries.jsonl a replay may take the ticks of as
// checked: those checked.json covers, short of the log's latest state.KeptTicks ticks. It is 0 when the file doesn't
// hold for this log.
func ticksChecked(dir string) int64 {
	raw, err := os.ReadFile(filepath.Join(dir, checkedFile))
	if err != nil {
		return 0
	}
	var c checkedLog
	if json.Unmarshal(raw, &c) != nil || c.Entries <= 0 {
		return 0
	}
	f, err := os.Open(filepath.Join(dir, "entries.jsonl"))
	if err != nil {
		return 0
	}
	defer f.Close()
	var tree tlog.Tree
	var ticks []int64 // the latest
	r := bufio.NewReaderSize(f, 1<<16)
	for n := int64(0); ; n++ {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			break // a line cut short is fetched again
		}
		var e host.Entry
		if err != nil || json.Unmarshal(line, &e) != nil {
			return 0
		}
		if n < c.Entries {
			tree.Add(tlog.LeafFor(e.Message))
		}
		if !bytes.Contains(line, []byte(`"oas":"clock.tick"`)) {
			continue
		}
		var m proto.Message
		if json.Unmarshal(e.Message, &m) != nil {
			return 0
		}
		if a, ok := m.Action(); ok && a.Kind == "clock.tick" {
			if ticks = append(ticks, n); len(ticks) > state.KeptTicks {
				ticks = ticks[1:]
			}
		}
	}
	if len(ticks) < state.KeptTicks || tree.Size() != c.Entries {
		return 0
	}
	if root, err := tree.Root(c.Entries); err != nil || base64.StdEncoding.EncodeToString(root[:]) != c.Root {
		return 0
	}
	return min(ticks[0], c.Entries)
}
