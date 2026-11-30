package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

type summary struct {
	Entries int64  `json:"entries"`
	Root    string `json:"root"`
}

func getSummary(t *testing.T, swarmURL string) summary {
	t.Helper()
	resp, err := http.Get(swarmURL + "/summary")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s summary
	json.NewDecoder(resp.Body).Decode(&s)
	return s
}

func post(b *bridge.Bridge, text string) (bridge.Result, error) {
	return b.Send(context.Background(), map[string]any{"oas": "msg.post"}, text, nil, "")
}

func skipAsRoot(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes through the read-only folders these tests use to fail a write")
	}
}

// A write the host can't make, as on a full disk, must leave its replica as its log is. It used to apply the entry to
// its replica before writing it, so the replica kept an entry the log never got: the author's next message was refused
// as out of chain, and the host's root parted from every bridge's.
func TestHostKeepsItsReplicaWhenAWriteFails(t *testing.T) {
	skipAsRoot(t)
	hostKey, founderKey := proto.NewKey(), proto.NewKey()
	drandURL := fakeDrand(t)
	r := startHost(t, t.TempDir(), hostKey, drandURL, "", "")
	url, id := createSwarm(t, r, founderKey)
	b := member(t, url, id, "founder", founderKey, r.url, "")
	if _, err := post(b, "first"); err != nil {
		t.Fatal(err)
	}
	before := getSummary(t, url)
	msgs := filepath.Join(r.dir, "swarms", "integrity", "msgs")
	if err := os.Chmod(msgs, 0o500); err != nil {
		t.Fatal(err)
	}
	if _, err := post(b, "lost to the disk"); err == nil {
		t.Fatal("the host logged a message it couldn't write")
	}
	os.Chmod(msgs, 0o755)
	if after := getSummary(t, url); after != before {
		t.Fatalf("a failed write changed the host's replica: %+v, before %+v", after, before)
	}
	if _, err := post(b, "after the disk came back"); err != nil {
		t.Fatalf("the host refuses the author's next message: %v", err)
	}
	sum := getSummary(t, url)
	if root := b.Status()["root"]; root != sum.Root {
		t.Fatalf("the host's root %s isn't the bridge's %s", sum.Root, root)
	}
	revived := startHost(t, r.dir, hostKey, drandURL, "", "")
	if again := getSummary(t, revived.url+"/s/integrity"); again != sum {
		t.Fatalf("restarted, the host holds %+v, before %+v", again, sum)
	}
}

// A host stopped while creating a swarm, before the genesis reached the log, used to come back serving an empty swarm
// under the name, which then could never be created.
func TestHostForgetsACreateThatNeverLogged(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "swarms", "integrity", "log"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "swarms", "integrity", "log", "leaves"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r := startHost(t, dir, proto.NewKey(), fakeDrand(t), "", "")
	createSwarm(t, r, proto.NewKey())
}
