package host

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// Replaying a log is one goroutine, and under rules 4 a third of it was verifying each tick's BLS signature. An ahead
// reads a log's messages from msgs/ in order while every core decodes them and verifies their ticks' signatures ahead
// of the replay: beacon remembers a signature it verified, and the replay's own check of the tick then costs a hash.
// It decides nothing: a tick that doesn't verify here is left to the replay, which checks every one.
type ahead struct {
	entries chan chan decoded // in the log's order, each filled once its message is decoded
	done    chan struct{}
	key     atomic.Pointer[string] // the beacon key ticks are verified under, once the replay knows it
}

type decoded struct {
	m   proto.Message
	err error
}

// aheadEntries is how many entries an ahead decodes past the one the replay is at, well within what beacon remembers.
const aheadEntries = 1024

// msgPath is where a swarm's folder keeps the message of a log's leaf.
func msgPath(dir string, leaf []byte) string {
	return filepath.Join(dir, "msgs", hex.EncodeToString(leaf))
}

func readAhead(dir string, l *tlog.Log) *ahead {
	a := &ahead{entries: make(chan chan decoded, aheadEntries), done: make(chan struct{})}
	type job struct {
		path string
		to   chan decoded
	}
	jobs := make(chan job)
	for range runtime.GOMAXPROCS(0) {
		go func() {
			for j := range jobs {
				j.to <- a.read(j.path)
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i := range l.Size() {
			to := make(chan decoded, 1)
			select {
			case a.entries <- to:
			case <-a.done:
				return
			}
			jobs <- job{msgPath(dir, l.Leaf(i)), to}
		}
	}()
	return a
}

// next is the log's next message. The replay takes no more than the log holds.
func (a *ahead) next() (proto.Message, error) {
	d := <-<-a.entries
	return d.m, d.err
}

// verify has the ticks read from here on verified under key.
func (a *ahead) verify(key string) {
	if k := a.key.Load(); k == nil || *k != key {
		a.key.Store(&key)
	}
}

// stop ends the reading; a replay that ended early leaves entries unread.
func (a *ahead) stop() { close(a.done) }

func (a *ahead) read(path string) (d decoded) {
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &d.m)
	}
	if err != nil {
		return decoded{err: err}
	}
	key := a.key.Load()
	if key == nil {
		return d
	}
	var t struct {
		Round uint64 `json:"round"`
		Sig   string `json:"signature"`
	}
	if act, ok := d.m.Action(); ok && act.Kind == "clock.tick" && act.Decode(&t) == nil {
		beacon.VerifyHex(*key, t.Round, t.Sig)
	}
	return d
}
