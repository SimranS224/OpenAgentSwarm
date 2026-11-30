package e2e

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
	"github.com/earakely-scale/OpenAgentSwarm/internal/witness"
)

func getText(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s %s", url, resp.Status, raw)
	}
	return string(raw)
}

// TestHostAndWitnessSpeakTlogWitness runs a host against a c2sp.org/tlog-witness witness that knows no swarm in
// advance: the host lists each swarm's log at /witness/logs, the witness learns a new swarm from that list when its
// first checkpoint arrives, and the host's checkpoints carry the witness's cosignature/v1 line. A restarted host,
// which no longer knows what the witness last cosigned, takes the size from the witness's 409 and goes on.
func TestHostAndWitnessSpeakTlogWitness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	drandURL := fakeDrand(t)
	w, err := witness.New(t.TempDir(), "witness.example/w1", proto.NewKey())
	if err != nil {
		t.Fatal(err)
	}
	wsrv := httptest.NewServer(w.Handler())
	defer wsrv.Close()
	hostKey, dir := proto.NewKey(), t.TempDir()
	a := startHost(t, dir, hostKey, drandURL, wsrv.URL, w.VKey())
	w.AddLogList(ctx, a.url+"/witness/logs")

	if logs := getText(t, a.url+"/witness/logs"); logs != "logs/v0\n" {
		t.Fatalf("a host with no swarms lists %q", logs)
	}
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, a, founder, state.Policy{Listed: false})
	_, vkey := hostVKey(t, a.url)
	origin := "test-host/s/" + id + "/0"
	if logs := getText(t, a.url+"/witness/logs"); logs != "logs/v0\nvkey "+vkey+"\norigin "+origin+"\n" {
		t.Fatalf("the host's log list:\n%s", logs)
	}

	fa := member(t, url, id, "founder", founder, a.url, w.VKey())
	goWait(t, ctx, func(ctx context.Context) { fa.Follow(ctx) })
	if _, err := fa.Send(ctx, map[string]any{"oas": "msg.post"}, "hello", nil, ""); err != nil {
		t.Fatal(err)
	}
	cp := getText(t, url+"/checkpoint")
	if tlog.Cosigners([]byte(cp), []string{w.VKey()}) != 1 || !strings.Contains(cp, "\n— witness.example/w1 ") {
		t.Fatalf("the checkpoint isn't cosigned:\n%s", cp)
	}
	if err := fa.CheckCheckpoint(ctx); err != nil {
		t.Fatal(err)
	}
	if got := string(w.Checkpoint(origin)); !strings.HasPrefix(cp, strings.SplitN(got, "\n\n", 2)[0]) {
		t.Fatalf("the witness's record:\n%s", got)
	}

	// The host restarts from its data, so it no longer knows what the witness cosigned last.
	dirB := t.TempDir()
	copyDir(t, dir, dirB)
	b := startHost(t, dirB, hostKey, drandURL, wsrv.URL, w.VKey())
	urlB := b.url + strings.TrimPrefix(url, a.url)
	cpB := getText(t, urlB+"/checkpoint")
	if tlog.Cosigners([]byte(cpB), []string{w.VKey()}) != 1 {
		t.Fatalf("after a restart the checkpoint isn't cosigned:\n%s", cpB)
	}
}
