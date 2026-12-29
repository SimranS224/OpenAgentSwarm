package index

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/earakely-scale/OpenAgentSwarm/internal/discover"
	"github.com/earakely-scale/OpenAgentSwarm/internal/durable"
)

// Each host's catalog as the index last read it whole is kept in its folder, so a start that can't read a catalog, a
// host restarting beside it say, follows the swarms that host listed then from the replicas it holds, rather than
// answering that it knows none of them.

// savedSwarm is a swarm as a catalog read found it, with what discover.Swarm derives and leaves out of its JSON.
type savedSwarm struct {
	discover.Swarm
	SavedDrandChain string `json:"drand_chain,omitempty"`
	SavedScore      int    `json:"score,omitempty"`
}

type savedCatalog struct {
	Host   string       `json:"host"`
	Swarms []savedSwarm `json:"swarms"`
}

func (x *Index) catalogPath(host string) string {
	sum := sha256.Sum256([]byte(host))
	return filepath.Join(x.Dir, "catalogs", hex.EncodeToString(sum[:8])+".json")
}

// saveCatalog keeps a whole read of host's catalog, writing only when it differs from the one kept.
func (x *Index) saveCatalog(host string, found []discover.Swarm) {
	c := savedCatalog{Host: host, Swarms: make([]savedSwarm, len(found))}
	for i, sw := range found {
		c.Swarms[i] = savedSwarm{Swarm: sw, SavedDrandChain: sw.DrandChain, SavedScore: sw.Score}
	}
	raw, _ := json.Marshal(c)
	path := x.catalogPath(host)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, raw) {
		return
	}
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = durable.WriteFile(path, raw, 0o600)
	}
	if err != nil {
		x.Log.Printf("catalog %s: keeping it: %v", host, err)
	}
}

// withSaved adds to what a read of host's catalog found, one that didn't read it whole, the swarms its last whole read
// listed that this one didn't find and the index doesn't follow already, as after a start: one it follows stays as
// it is while its host's catalog goes unread.
func (x *Index) withSaved(host string, found []discover.Swarm) []discover.Swarm {
	raw, err := os.ReadFile(x.catalogPath(host))
	if err != nil {
		return found
	}
	var c savedCatalog
	if json.Unmarshal(raw, &c) != nil || c.Host != host {
		return found
	}
	have := map[string]bool{}
	for _, sw := range found {
		have[sw.ID] = true
	}
	n := len(found)
	x.mu.Lock()
	for id := range x.swarms {
		have[id] = true
	}
	x.mu.Unlock()
	for _, s := range c.Swarms {
		if !have[s.ID] {
			sw := s.Swarm
			sw.DrandChain, sw.Score = s.SavedDrandChain, s.SavedScore
			found = append(found, sw)
		}
	}
	if len(found) > n {
		x.Log.Printf("catalog %s: following the %d swarms its last whole read listed that this one didn't find", host,
			len(found)-n)
	}
	return found
}
