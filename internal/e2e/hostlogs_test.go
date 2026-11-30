package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sumtlog "golang.org/x/mod/sumdb/tlog"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// TestThreeSwarmsOneHost has three clients send messages (OAS_HOST_MESSAGES, default 600; CI sends 5,000) between
// them to three swarms on one host, then checks each swarm's log as an outsider would: its checkpoint verifies with
// the host's key and names the swarm's own origin, the logs grew independently, every entry read from the public
// entry bundles has an inclusion proof from the hash tiles that checks against its checkpoint's root, and each sent
// message is the entry its send was answered with. Then it checks the host refuses a taken name and a bad genesis,
// and that a restarted host holds every entry.
func TestThreeSwarmsOneHost(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	total := 600
	if n, err := strconv.Atoi(os.Getenv("OAS_HOST_MESSAGES")); err == nil && n >= 3 {
		total = n
	}
	cfg := host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: time.Hour, RatePerMin: 1 << 30}
	r := startHostConfig(t, cfg)
	_, vkey := hostVKey(t, r.url)
	type swarm struct {
		name, url, id string
		sent          []bridge.Result
	}
	swarms := []*swarm{{name: "alpha"}, {name: "beta"}, {name: "gamma"}}
	var wg sync.WaitGroup
	errs := make(chan error, len(swarms))
	for i, s := range swarms {
		founder := proto.NewKey()
		s.url, s.id = createNamedSwarm(t, r, founder, s.name)
		b := member(t, s.url, s.id, "founder", founder, r.url, "")
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
		n := total / len(swarms)
		if i < total%len(swarms) {
			n++
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < n; j++ {
				res, err := b.Send(ctx, map[string]any{"oas": "msg.post"}, fmt.Sprintf("%s %d", s.name, j), nil, "")
				if err != nil {
					errs <- fmt.Errorf("%s message %d: %w", s.name, j, err)
					return
				}
				s.sent = append(s.sent, res)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	origins, roots := map[string]bool{}, map[sumtlog.Hash]bool{}
	sent := 0
	for _, s := range swarms {
		sent += len(s.sent)
		cp := fetchCheckpoint(t, s.url, vkey)
		if want := "/s/" + s.id + "/0"; !strings.HasSuffix(cp.Origin, want) {
			t.Fatalf("%s: checkpoint origin %q, want one ending %q", s.name, cp.Origin, want)
		}
		if origins[cp.Origin] || roots[cp.Root] {
			t.Fatalf("%s shares an origin or a root with another swarm", s.name)
		}
		origins[cp.Origin], roots[cp.Root] = true, true
		if last := s.sent[len(s.sent)-1].Index; cp.Size <= last {
			t.Fatalf("%s: checkpoint size %d doesn't cover its last message at %d", s.name, cp.Size, last)
		}
		tiles := &httpTiles{base: s.url, cache: map[string][]byte{}}
		thr := sumtlog.TileHashReader(sumtlog.Tree{N: cp.Size, Hash: cp.Root}, tiles)
		leaves := tiles.leaves(t, cp.Size)
		for i, leaf := range leaves {
			p, err := sumtlog.ProveRecord(cp.Size, int64(i), thr)
			if err != nil {
				t.Fatalf("%s entry %d: no inclusion proof: %v", s.name, i, err)
			}
			if err := sumtlog.CheckRecord(p, cp.Size, cp.Root, int64(i), sumtlog.RecordHash(leaf)); err != nil {
				t.Fatalf("%s entry %d: inclusion proof doesn't check: %v", s.name, i, err)
			}
		}
		forged := append([]byte{}, leaves[len(leaves)-1]...)
		forged[0] ^= 1
		last := int64(len(leaves) - 1)
		if p, _ := sumtlog.ProveRecord(cp.Size, last, thr); sumtlog.CheckRecord(p, cp.Size, cp.Root, last,
			sumtlog.RecordHash(forged)) == nil {
			t.Fatalf("%s: an altered entry checked against the root", s.name)
		}
		for _, res := range s.sent {
			if got := "sha256:" + hex.EncodeToString(leaves[res.Index]); got != res.ID {
				t.Fatalf("%s: entry %d is %s, but the send of %s was answered with that index", s.name, res.Index, got,
					res.ID)
			}
		}
	}
	if sent != total {
		t.Fatalf("sent %d, want %d", sent, total)
	}

	g := state.Genesis{Kind: "swarm.genesis", Name: "alpha", Goal: "Take a name in use", Join: state.Join{Mode: "open"},
		HostKey: r.h.HostKey(), Policy: state.Policy{Listed: true}, Rules: oneAccept}
	if code, body := postGenesis(t, r.url, signedGenesis(t, g, proto.NewKey())); code == http.StatusOK ||
		!strings.Contains(body, "taken") {
		t.Fatalf("a second swarm named alpha: %d %s", code, body)
	}
	g.Name = "delta"
	raw, _ := json.Marshal(signedGenesis(t, g, proto.NewKey()))
	bad := bytes.Replace(raw, []byte("Take a name in use"), []byte("Take a name in usE"), 1)
	if bytes.Equal(bad, raw) {
		t.Fatal("the goal isn't in the genesis as sent")
	}
	if code, body := postGenesis(t, r.url, json.RawMessage(bad)); code == http.StatusOK {
		t.Fatalf("a genesis altered after signing was accepted: %s", body)
	}
	if code, body := postGenesis(t, r.url, json.RawMessage(`{"kind":"swarm.genesis"}`)); code == http.StatusOK {
		t.Fatalf("a malformed genesis was accepted: %s", body)
	}

	revived := startHostConfig(t, host.Config{Dir: cfg.Dir, Name: cfg.Name, Key: cfg.Key, DrandURL: cfg.DrandURL,
		AllowCreate: true, TickEvery: time.Hour, RatePerMin: 1 << 30})
	for _, s := range swarms {
		if again, before := getSummary(t, revived.url+"/s/"+s.name), getSummary(t, s.url); again != before {
			t.Fatalf("restarted, the host holds %+v for %s, before %+v", again, s.name, before)
		}
	}
}

func signedGenesis(t *testing.T, g state.Genesis, founder ed25519.PrivateKey) proto.Message {
	t.Helper()
	m, _ := proto.NewMessage("", g, "")
	if err := proto.Sign(&m, proto.Meta{Author: "founder", N: 1}, founder); err != nil {
		t.Fatal(err)
	}
	return m
}

func postGenesis(t *testing.T, hostURL string, m any) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"message": m})
	resp, err := http.Post(hostURL+"/api/swarms", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func createNamedSwarm(t *testing.T, r *hostRig, founder ed25519.PrivateKey, name string) (swarmURL, swarmID string) {
	t.Helper()
	g := state.Genesis{Kind: "swarm.genesis", Name: name, Goal: "Say things", Join: state.Join{Mode: "open"},
		HostKey: r.h.HostKey(), Policy: state.Policy{Listed: true}, Rules: oneAccept}
	m, _ := proto.NewMessage("", g, "")
	if err := proto.Sign(&m, proto.Meta{Author: "founder", N: 1}, founder); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"message": m})
	resp, err := http.Post(r.url+"/api/swarms", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create %s: %s", name, raw)
	}
	var out struct{ Swarm, URL string }
	json.Unmarshal(raw, &out)
	waitEntries(t, out.URL, 2)
	return out.URL, out.Swarm
}

func fetchCheckpoint(t *testing.T, swarmURL, vkey string) *tlog.Checkpoint {
	t.Helper()
	resp, err := http.Get(swarmURL + "/checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	signed, _ := io.ReadAll(resp.Body)
	cp, err := tlog.ParseCheckpoint(signed, vkey)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	return cp
}

// httpTiles reads a swarm's c2sp.org/tlog-tiles over HTTP for x/mod's tile hash reader, caching what it read.
type httpTiles struct {
	base  string
	mu    sync.Mutex
	cache map[string][]byte
}

func (h *httpTiles) Height() int { return 8 }

func (h *httpTiles) ReadTiles(tiles []sumtlog.Tile) ([][]byte, error) {
	out := make([][]byte, len(tiles))
	for i, tile := range tiles {
		b, err := h.get(tile)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

func (h *httpTiles) SaveTiles([]sumtlog.Tile, [][]byte) {}

func (h *httpTiles) get(tile sumtlog.Tile) ([]byte, error) {
	path := strings.TrimPrefix(tile.Path(), "tile/8/")
	if strings.HasPrefix(path, "data/") {
		path = "entries/" + strings.TrimPrefix(path, "data/")
	}
	h.mu.Lock()
	b, ok := h.cache[path]
	h.mu.Unlock()
	if ok {
		return b, nil
	}
	resp, err := http.Get(h.base + "/tile/" + path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tile %s: %s", path, b)
	}
	h.mu.Lock()
	h.cache[path] = b
	h.mu.Unlock()
	return b, nil
}

// leaves reads the first n leaves from the entry bundles, each a big-endian uint16 length and the leaf.
func (h *httpTiles) leaves(t *testing.T, n int64) [][]byte {
	t.Helper()
	var out [][]byte
	for k := int64(0); k*256 < n; k++ {
		w := n - k*256
		if w > 256 {
			w = 256
		}
		b, err := h.get(sumtlog.Tile{H: 8, L: -1, N: k, W: int(w)})
		if err != nil {
			t.Fatal(err)
		}
		for len(b) > 0 {
			if len(b) < 2 {
				t.Fatal("a truncated entry bundle")
			}
			l := int(binary.BigEndian.Uint16(b))
			if len(b) < 2+l {
				t.Fatal("a truncated entry bundle")
			}
			out = append(out, b[2:2+l])
			b = b[2+l:]
		}
	}
	if int64(len(out)) != n {
		t.Fatalf("read %d leaves from the bundles, want %d", len(out), n)
	}
	return out
}
