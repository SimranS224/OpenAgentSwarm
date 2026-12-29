package bridge

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Under rules 4 every tick's BLS signature is verified on replay, two pairings a tick, which is most of what a tick
// costs. A replay is one goroutine, so prefetchTicks verifies the ticks of entries.jsonl ahead of it on the other
// cores: beacon remembers each signature it verified, and the replay's own check of the tick then costs a hash.

// prefetchTicksOn lets a test replay without the prefetch.
var prefetchTicksOn = true

// prefetchAhead bounds how many ticks the prefetch verifies ahead of the replay, well within what beacon remembers.
const prefetchAhead = 8192

// replayAt is where a replay is, for the prefetch beside it: the entry it is at, and the key the swarm's ticks verify
// under there, nil until the swarm is on rules 4.
type replayAt struct {
	index atomic.Int64
	key   atomic.Pointer[string]
}

// at records that the replay has applied entry i, leaving the swarm at st.
func (r *replayAt) at(i int64, st *state.State) {
	r.index.Store(i)
	if st.RulesIn() < 4 {
		return
	}
	if key := st.BeaconKey(); r.key.Load() == nil || *r.key.Load() != key {
		r.key.Store(&key)
	}
}

// prefetchTicks reads path on its own and verifies its ticks' signatures, at most prefetchAhead ticks ahead of the
// replay, until it reaches the end or stop closes. It starts once the replay reaches rules 4, whose ticks are the
// first verified, and passes over the entries the replay is past. It only reads: a tick it can't verify, a line it
// can't decode, or ticks a later policy.set moved to another key are left to the replay, which checks every tick
// whatever this did. It passes over the first from entries, whose ticks the replay takes as checked.
func prefetchTicks(path string, replayed *replayAt, from int64, stop <-chan struct{}) {
	for replayed.key.Load() == nil {
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	type tick struct {
		index int64
		round uint64
		sig   []byte
	}
	var batch, queued []tick
	flush := func() {
		key, err := hex.DecodeString(*replayed.key.Load())
		if err != nil {
			batch = batch[:0]
			return
		}
		var wg sync.WaitGroup
		var next atomic.Int64
		for w := 0; w < runtime.GOMAXPROCS(0)-1; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := next.Add(1) - 1; i < int64(len(batch)); i = next.Add(1) - 1 {
					select {
					case <-stop:
						return
					default:
					}
					beacon.Verify(key, batch[i].round, batch[i].sig)
				}
			}()
		}
		wg.Wait()
		queued, batch = append(queued, batch...), batch[:0]
	}
	for n := int64(0); ; n++ { // entry n is on line n
		line, err := r.ReadBytes('\n')
		if err != nil {
			if err == io.EOF && len(batch) > 0 {
				flush()
			}
			return
		}
		select {
		case <-stop:
			return
		default:
		}
		if n < max(from, replayed.index.Load()) || !bytes.Contains(line, []byte(`"oas":"clock.tick"`)) {
			continue
		}
		var e host.Entry
		var m proto.Message
		var t struct {
			Round uint64 `json:"round"`
			Sig   string `json:"signature"`
		}
		if json.Unmarshal(line, &e) != nil || json.Unmarshal(e.Message, &m) != nil {
			continue
		}
		act, ok := m.Action()
		if !ok || act.Kind != "clock.tick" || act.Decode(&t) != nil {
			continue
		}
		sig, err := hex.DecodeString(t.Sig)
		if err != nil {
			continue
		}
		batch = append(batch, tick{e.Index, t.Round, sig})
		if len(batch) < 256 {
			continue
		}
		for {
			done := replayed.index.Load()
			for len(queued) > 0 && queued[0].index < done {
				queued = queued[1:]
			}
			if len(queued)+len(batch) <= prefetchAhead {
				break
			}
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		flush()
	}
}
