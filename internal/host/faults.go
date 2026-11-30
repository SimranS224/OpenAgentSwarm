//go:build faults

package host

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// A test-bed build (go build -tags faults) has fault modes for the chaos suite and the bed. Release builds leave this
// file out, so they have none. On the bed, the file OAS_FAULT_CENSOR_FILE names lists agents to refuse,
// comma-separated, read at every message. CI looks for that name in a release binary, so keep it.
var faults = struct {
	sync.Mutex
	refused          map[*Swarm]map[string]bool
	stalled, rewrite map[*Swarm]bool
}{refused: map[*Swarm]map[string]bool{}, stalled: map[*Swarm]bool{}, rewrite: map[*Swarm]bool{}}

func init() {
	faultRefuse = func(s *Swarm, author string) bool {
		faults.Lock()
		on := faults.refused[s][author]
		faults.Unlock()
		if on {
			return true
		}
		raw, err := os.ReadFile(os.Getenv("OAS_FAULT_CENSOR_FILE"))
		if err != nil {
			return false
		}
		for _, a := range strings.Split(strings.TrimSpace(string(raw)), ",") {
			if a == author {
				return true
			}
		}
		return false
	}
	faultStall = func(s *Swarm) bool {
		faults.Lock()
		defer faults.Unlock()
		return faults.stalled[s]
	}
	faultServe = func(s *Swarm, out []Entry) []Entry {
		faults.Lock()
		on := faults.rewrite[s]
		faults.Unlock()
		if !on {
			return out
		}
		changed := make([]Entry, len(out))
		for i, e := range out {
			e.Message = bytes.Replace(e.Message, []byte(`"ROLE_USER"`), []byte(`"ROLE_AGENT"`), 1)
			changed[i] = e
		}
		return changed
	}
}

// Refuse makes the host refuse an author's messages to this swarm (and so drop its votes) with a rules error the rules
// don't make.
func (s *Swarm) Refuse(author string, on bool) {
	faults.Lock()
	defer faults.Unlock()
	if faults.refused[s] == nil {
		faults.refused[s] = map[string]bool{}
	}
	faults.refused[s][author] = on
}

// FaultSwarm is a swarm this host serves, for setting its faults.
func (h *Host) FaultSwarm(handle string) *Swarm { return h.swarm(handle) }

// Stall makes the host take no messages and tick no more for this swarm, while it keeps serving what it has.
func (s *Swarm) Stall(on bool) {
	faults.Lock()
	defer faults.Unlock()
	faults.stalled[s] = on
}

// Rewrite makes the host serve this swarm's entries with altered bytes.
func (s *Swarm) Rewrite(on bool) {
	faults.Lock()
	defer faults.Unlock()
	faults.rewrite[s] = on
}

// ForceAppend logs m without checking it against the rules: a forged message, a minted member, or a tick that bends
// time. The host's own replica skips it, as every honest replica must.
func (s *Swarm) ForceAppend(m proto.Message) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, canonical, err := proto.ID(m)
	if err != nil {
		return 0, err
	}
	index := s.log.Size()
	leaf := tlog.LeafFor(canonical)
	if err := writeSync(filepath.Join(s.dir, "msgs", hex.EncodeToString(leaf)), canonical); err != nil {
		return 0, err
	}
	if _, err := s.log.Append(leaf); err != nil {
		return 0, err
	}
	s.msgs, s.ids = append(s.msgs, canonical), append(s.ids, id)
	s.st.Entries = index + 1
	s.sinceTick++
	for ch := range s.subs {
		select {
		case ch <- index + 1:
		default:
		}
	}
	return index, nil
}
