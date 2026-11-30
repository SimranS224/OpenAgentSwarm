package relay

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// A mailbox entry whose write a crash or a full disk cut short was never acknowledged; the next entry must not land
// behind it. It used to: the relay read up to the torn line, numbered the next message as if the rest weren't there,
// and on its next start lost every entry after the tear, then handed their indexes out again.
func TestRelayCutsATornEntry(t *testing.T) {
	drand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"round":1000,"randomness":"00","signature":"00"}`)
	}))
	defer drand.Close()
	dir := t.TempDir()
	swarm := proto.SwarmIDFromGenesis("sha256:" + fmt.Sprintf("%064x", 1))
	key := proto.NewKey()
	msg := func(n uint64) proto.Message {
		m, err := proto.NewMessage(swarm, map[string]any{"oas": "msg.post"}, fmt.Sprint("message ", n))
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Sign(&m, proto.Meta{Swarm: swarm, Author: "a", N: n}, key); err != nil {
			t.Fatal(err)
		}
		return m
	}
	open := func() *Relay {
		r, err := Open(dir, "relay", drand.URL)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := open()
	for n := uint64(1); n <= 2; n++ {
		if _, err := r.Post(context.Background(), swarm, msg(n)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "swarms", swarm+".jsonl")
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"index":2,"message":{"kind":"mess`)
	f.Close()
	r = open()
	e, err := r.Post(context.Background(), swarm, msg(3))
	if err != nil || e.Index != 2 {
		t.Fatalf("after a torn entry the next message is entry %d (%v), want 2", e.Index, err)
	}
	entries, err := open().Entries(swarm, 0, 10)
	if err != nil || len(entries) != 3 {
		t.Fatalf("restarted, the relay serves %d entries (%v), want 3", len(entries), err)
	}
	for i, e := range entries {
		if rec, err := OpenReceipt(e.Receipt, r.VKey()); err != nil || rec.Index != int64(i) {
			t.Fatalf("entry %d has receipt %+v (%v)", i, rec, err)
		}
	}
	// A whole entry that is damaged isn't a cut-short write: the relay serves nothing rather than renumber.
	raw, _ := os.ReadFile(path)
	raw[10] = '!'
	os.WriteFile(path, raw, 0o600)
	if _, err := open().Entries(swarm, 0, 10); err == nil {
		t.Fatal("the relay served a damaged mailbox")
	}
}
