package host

import (
	"encoding/base64"
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/earakely-scale/OpenAgentSwarm/internal/durable"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// Most of what a replay costs is checking each tick again: the state root it names and its beacon signature. A host
// that has applied every entry of a log, refusing none, says so in the swarm's checked.json, and its next start takes
// those entries' ticks as checked. It still applies every entry, and still checks the latest ticks: their roots commit
// to the whole state, so a build that replays the log to another state finds out there and checks every tick after all.
//
// The latest roots alone wouldn't do. A host before this one may have logged a tick the rules refuse and gone on as if
// they had taken it, and the roots it named since agree with each other, not with any member's replica. So the file
// counts only for the host whose key it names, over a log with the root it names.
type checkedLog struct {
	Host    string `json:"host"`
	Entries int64  `json:"entries"`
	Root    string `json:"root"`
}

const (
	checkedFile = "checked.json"
	// checkedEvery is how many entries a host logs before it writes the file again.
	checkedEvery = 1024
	// tickSearch is how far back from the log's end ticksChecked looks for the ticks a start checks.
	tickSearch = 1024
)

// saveChecked writes that the rules took every entry of the log. Without the file a start only takes longer, so a
// failure is logged and tried again as many entries later.
func (s *Swarm) saveChecked() {
	n := s.log.Size()
	s.checked = n
	root, err := s.log.Root(n)
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(checkedLog{s.h.HostKey(), n, base64.StdEncoding.EncodeToString(root[:])})
		if err == nil {
			err = durable.WriteFile(filepath.Join(s.dir, checkedFile), raw, 0o600)
		}
	}
	if err != nil {
		log.Printf("swarm %s: %s: %v", s.Handle, checkedFile, err)
	}
}

// ticksChecked is how many of a log's first entries a replay may take the ticks of as checked: those checked.json
// covers, short of the log's latest state.KeptTicks ticks, whose maps the host keeps. It is 0 when the file doesn't
// hold for this host and log, or the log's end holds too few ticks.
func (h *Host) ticksChecked(dir string, l *tlog.Log) int64 {
	raw, err := os.ReadFile(filepath.Join(dir, checkedFile))
	if err != nil {
		return 0
	}
	var c checkedLog
	if json.Unmarshal(raw, &c) != nil || c.Host != h.HostKey() || c.Entries <= 0 || c.Entries > l.Size() {
		return 0
	}
	if root, err := l.Root(c.Entries); err != nil || base64.StdEncoding.EncodeToString(root[:]) != c.Root {
		return 0
	}
	ticks := 0
	for i := l.Size() - 1; i >= max(0, l.Size()-tickSearch); i-- {
		var m proto.Message
		raw, err := os.ReadFile(msgPath(dir, l.Leaf(i)))
		if err != nil || json.Unmarshal(raw, &m) != nil {
			return 0
		}
		if a, ok := m.Action(); ok && a.Kind == "clock.tick" {
			if ticks++; ticks == state.KeptTicks {
				return min(i, c.Entries)
			}
		}
	}
	return 0
}
