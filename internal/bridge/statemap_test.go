package bridge

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestPollDrandVerifiesUnderRules4 checks that a rules-4 bridge takes drand's round for its frozen-clock check only
// from a beacon that verifies under the key the swarm pins, so whoever answers for drand can't make an honest host
// look stalled.
func TestPollDrandVerifiesUnderRules4(t *testing.T) {
	chain := beacon.NewSigner([]byte("bridge tests"))
	sig := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"round":1300,"randomness":"00","signature":"%s"}`, sig)
	}))
	defer srv.Close()
	st := state.New()
	st.Rules, st.Round = 4, 1000
	st.Policy.Beacon = &state.Beacon{ChainHash: strings.Repeat("ab", 32), PublicKey: chain.PublicKeyHex(), Period: 3,
		Scheme: beacon.Scheme}
	st.Proposals["p-1"] = &state.Proposal{ID: "p-1", Status: "open"}
	b := &Bridge{st: st, cfg: Config{Agent: "alice", DrandURL: srv.URL}}
	for _, s := range []string{"00", hex.EncodeToString(beacon.NewSigner([]byte("another chain")).Sign(1300)),
		hex.EncodeToString(chain.Sign(1299))} {
		sig = s
		b.drandAt, b.drand = b.drandAt.AddDate(-1, 0, 0), nil // a new client: drand's caches its answer for a second
		b.pollDrand(context.Background())
		if b.drandRound != 0 || len(b.alarms) != 0 {
			t.Fatalf("a beacon that isn't the chain's moved drand to %d: %v", b.drandRound, b.alarms)
		}
	}
	sig = hex.EncodeToString(chain.Sign(1300))
	b.drandAt, b.drand = b.drandAt.AddDate(-1, 0, 0), nil
	b.pollDrand(context.Background())
	if b.drandRound != 1300 || b.failureLocked() != "stall" {
		t.Fatalf("the chain's beacon: drand round %d, finding %q", b.drandRound, b.failureLocked())
	}
}
