package e2e

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// TestConcurrentCheckpointsKeepTheWitness has many readers fetch a growing swarm's checkpoint at once, as members'
// bridges do. Each fetch of a new size asks the witness to cosign it; a round for a smaller size that reaches the
// witness after one for a larger size must not cost the host its witness, so the latest checkpoint is always
// cosigned within moments of the last entry.
func TestConcurrentCheckpointsKeepTheWitness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, err := witness.New(t.TempDir(), "witness.example/w1", proto.NewKey())
	if err != nil {
		t.Fatal(err)
	}
	wsrv := httptest.NewServer(w.Handler())
	defer wsrv.Close()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), wsrv.URL, w.VKey())
	w.AddLogList(ctx, r.url+"/witness/logs")
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true})
	fb := member(t, url, id, "founder", founder, r.url, w.VKey())
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	_, hostVK := hostVKey(t, r.url)
	fetch := func() []byte {
		resp, err := http.Get(url + "/checkpoint")
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return raw
	}
	readers, stop := make(chan struct{}), make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { readers <- struct{}{} }()
			for {
				select {
				case <-stop:
					return
				case <-time.After(10 * time.Millisecond):
					fetch()
				}
			}
		}()
	}
	for round := 0; round < 5; round++ {
		for i := 0; i < 6; i++ {
			if _, err := fb.Send(ctx, map[string]any{"oas": "msg.post"}, "entry", nil, ""); err != nil {
				t.Fatal(err)
			}
		}
		size := fb.State().Entries
		deadline := time.Now().Add(2 * time.Second)
		for {
			raw := fetch()
			cp, err := tlog.ParseCheckpoint(raw, hostVK, w.VKey())
			if err == nil && cp.Size >= size && tlog.Cosigners(raw, []string{w.VKey()}) == 1 {
				break
			}
			if time.Now().After(deadline) {
				close(stop)
				t.Fatalf("round %d: no cosigned checkpoint of %d entries within 2s; the host's is:\n%s", round, size, raw)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	close(stop)
	for i := 0; i < 8; i++ {
		<-readers
	}
}
