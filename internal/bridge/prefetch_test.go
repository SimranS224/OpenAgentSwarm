package bridge

import (
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestPrefetchStartsWhereRules4Do checks that the prefetch verifies nothing while the replay is on older rules, whose
// ticks aren't verified, and once the replay reaches rules 4, however late in the log, verifies the ticks from there on
// under the key the swarm is on, passing over those the replay is past.
func TestPrefetchStartsWhereRules4Do(t *testing.T) {
	if raceEnabled {
		t.Skip("signs and verifies ticks")
	}
	path := filepath.Join(t.TempDir(), "log.jsonl")
	g := newLoadLog(t, path, 1)
	g.chain = beacon.NewSigner([]byte("prefetch"))
	g.genesis(2)
	first := g.n
	var rounds []uint64
	for range 40 {
		g.tick()
		rounds = append(rounds, g.st.Round)
	}
	if err := g.w.Flush(); err != nil {
		t.Fatal(err)
	}
	pub, err := hex.DecodeString(g.chain.PublicKeyHex())
	if err != nil {
		t.Fatal(err)
	}
	remembered := func() (n int) {
		for _, r := range rounds {
			if beacon.Remembers(pub, r, g.chain.Sign(r)) {
				n++
			}
		}
		return n
	}
	beacon.Forget()

	var at replayAt
	at.at(first+9, &state.State{Rules: 3})
	if at.key.Load() != nil {
		t.Fatal("a swarm on rules 3 has a key to verify ticks under")
	}
	stop, done := make(chan struct{}), make(chan struct{})
	close(stop)
	prefetchTicks(path, &at, 0, stop) // returns, with the replay never reaching rules 4
	if n := remembered(); n != 0 {
		t.Fatalf("%d ticks verified before the replay reached rules 4", n)
	}

	at.at(first+10, g.st)
	go func() { defer close(done); prefetchTicks(path, &at, 0, make(chan struct{})) }()
	<-done
	if n := remembered(); n != 30 {
		t.Fatalf("%d ticks verified, want the 30 from the replay's entry on", n)
	}
}
