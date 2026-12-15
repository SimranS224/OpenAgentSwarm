package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestTheHostRefusesAChallengeLogNamedWithoutItsPrefix checks that the host doesn't log a challenge kind naming its
// log by a bare digest, which no rules version reads: a reader fetching the file compares "sha256:"-prefixed digests,
// so it could never fetch it as named, and a standby would never hold every file the log names again. The same log
// named in full is logged once the host holds the file.
func TestTheHostRefusesAChallengeLogNamedWithoutItsPrefix(t *testing.T) {
	h, err := New(Config{Dir: t.TempDir(), Name: "h.example", URL: "http://h.example", Key: proto.NewKey(),
		AllowCreate: true, DisableTicks: true, DrandURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	type author struct {
		id   string
		key  []byte
		n    uint64
		last string
	}
	sign := func(a *author, swarm string, action any) proto.Message {
		m, err := proto.NewMessage(swarm, action, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Sign(&m, proto.Meta{Swarm: swarm, Author: a.id, N: a.n + 1, Prev: a.last}, a.key); err != nil {
			t.Fatal(err)
		}
		return m
	}
	founder := &author{id: "founder", key: proto.NewKey()}
	mallory := &author{id: "mallory", key: proto.NewKey()}
	g := sign(founder, "", state.Genesis{Kind: "swarm.genesis", Name: "bare", Goal: "g", Join: state.Join{Mode: "open"},
		HostKey: h.HostKey(), Rules: 3, Policy: state.Policy{Voting: "all"}})
	s, err := h.Create(g)
	if err != nil {
		t.Fatal(err)
	}
	put := func(a *author, action map[string]any) error {
		_, id, err := s.append(sign(a, s.ID, action))
		if err == nil {
			a.n, a.last = a.n+1, id
		}
		return err
	}
	if err := put(mallory, map[string]any{"oas": "member.join", "harness": "test"}); err != nil {
		t.Fatal(err)
	}
	data := []byte("a log mallory uploaded\n")
	digest := proto.Digest(data)
	bare := strings.TrimPrefix(digest, "sha256:")
	os.MkdirAll(filepath.Join(s.dir, "files"), 0o755)
	if err := os.WriteFile(filepath.Join(s.dir, "files", bare), data, 0o644); err != nil { // as an upload stores it
		t.Fatal(err)
	}
	for _, kind := range []string{"task.challenge", "challenge.confirm", "challenge.reject"} {
		err := put(mallory, map[string]any{"oas": kind, "challenge": "x",
			"log": map[string]any{"name": "a", "digest": bare, "size": len(data)}})
		if err == nil || !strings.Contains(err.Error(), "sha256:") {
			t.Fatalf("the host logged a %s naming its log %q (%v)", kind, bare, err)
		}
	}
	if err := put(mallory, map[string]any{"oas": "challenge.reject", "challenge": "x",
		"log": map[string]any{"name": "a", "digest": digest, "size": len(data)}}); err != nil {
		t.Fatalf("the host refused a verdict naming its log in full: %v", err)
	}
}
