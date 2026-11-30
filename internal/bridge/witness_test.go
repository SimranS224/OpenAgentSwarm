package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// TestWitnessFromSpec names a witness by "<vkey>@<url>", as a c2sp.org/tlog-witness witness with no /info is named,
// or by an OAS witness's URL alone.
func TestWitnessFromSpec(t *testing.T) {
	c, _ := tlog.NewCosigner("witness.example/w1", proto.NewKey())
	w, err := WitnessFromSpec(context.Background(), c.VKey+"@https://witness.example/w1/")
	if err != nil || w.Name != "witness.example/w1" || w.URL != "https://witness.example/w1" || w.VKey != c.VKey {
		t.Fatalf("%v %+v", err, w)
	}
	if _, err := WitnessFromSpec(context.Background(), "nokey@https://witness.example"); err == nil {
		t.Fatal("a spec with a malformed key was accepted")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		json.NewEncoder(rw).Encode(map[string]string{"vkey": c.VKey})
	}))
	defer srv.Close()
	if w, err := WitnessFromSpec(context.Background(), srv.URL); err != nil || w.VKey != c.VKey || w.URL != srv.URL {
		t.Fatalf("by URL: %v %+v", err, w)
	}
}
