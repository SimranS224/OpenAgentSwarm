// Package drand reads the latest round of the drand quicknet beacon, the protocol clock.
package drand

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// Beacon is one drand round.
type Beacon struct {
	Round      uint64 `json:"round"`
	Randomness string `json:"randomness"`
	Signature  string `json:"signature"`
}

// Client fetches beacons, caching for a second.
type Client struct {
	URL  string
	HTTP *http.Client
	mu   sync.Mutex
	last Beacon
	at   time.Time
}

// New returns a client for the quicknet chain at url ("" for the public API).
func New(url string) *Client {
	if url == "" {
		url = proto.DrandURL
	}
	return &Client{URL: url, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Latest returns the latest round.
func (c *Client) Latest(ctx context.Context) (Beacon, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) < time.Second && c.last.Round > 0 {
		return c.last, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/public/latest", nil)
	if err != nil {
		return Beacon{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Beacon{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Beacon{}, fmt.Errorf("drand: %s", resp.Status)
	}
	var b Beacon
	if err := json.NewDecoder(resp.Body).Decode(&b); err != nil {
		return Beacon{}, err
	}
	if b.Round == 0 {
		return Beacon{}, fmt.Errorf("drand: empty beacon")
	}
	c.last, c.at = b, time.Now()
	return b, nil
}
