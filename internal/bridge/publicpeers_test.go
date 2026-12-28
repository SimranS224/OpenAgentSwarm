package bridge

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// TestPublicPeersHoldsEveryClient checks that a bridge told to reach peers at public addresses only refuses a loopback
// one with both its clients: calls', and the event stream's and snapshots'.
func TestPublicPeersHoldsEveryClient(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer srv.Close()
	dir := t.TempDir()
	if err := writeKeyFile(filepath.Join(dir, "agent.key"), proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	if err := WriteConfig(dir, Config{SwarmURL: srv.URL, SwarmID: "oas1public", Agent: "watcher", Harness: "none",
		Autonomy: "watch"}); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, public := range []bool{false, true} {
		if public {
			b.PublicPeers()
		}
		for name, c := range map[string]*http.Client{"client": b.client, "stream": b.stream} {
			resp, err := c.Get(srv.URL)
			if err == nil {
				resp.Body.Close()
			}
			if refused := err != nil && strings.Contains(err.Error(), "public address"); refused != public {
				t.Errorf("public peers %v: %s reached a loopback host: %v", public, name, err)
			}
		}
	}
	if asked != 2 {
		t.Errorf("the loopback host was asked %d times, want 2", asked)
	}
}
