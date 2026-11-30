// Package discover finds swarms: it reads swarm registries (AI Catalogs that nest hosts' catalogs), follows them to
// each swarm's Agent Card, and ranks matches on this machine, so a registry never sees what anyone searched for.
package discover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// Settings are the person's registry settings, overridden by an organization's managed file.
type Settings struct {
	Registries     []string `json:"registries"`
	PublicRegistry bool     `json:"public_registry"`
	JoinHosts      []string `json:"join_hosts,omitempty"`
	Managed        bool     `json:"-"`
}

// PublicRegistryURL is the project's public registry. It is empty until public services exist; until then every
// search uses private registries the person or their organization configures.
var PublicRegistryURL = ""

// ManagedPath is the organization-managed settings file, which wins over the person's.
var ManagedPath = "/etc/openagentswarm/managed.json"

// Load reads settings from home and the managed file. A managed file that exists but can't be read or parsed is an
// error: an organization's restrictions must fail closed, never silently fall away.
func Load(home string) (Settings, error) {
	var s Settings
	if raw, err := os.ReadFile(filepath.Join(home, "config.json")); err == nil {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, fmt.Errorf("%s: %w", filepath.Join(home, "config.json"), err)
		}
	}
	if _, err := os.Stat(ManagedPath); err == nil {
		raw, err := os.ReadFile(ManagedPath)
		if err != nil {
			return s, fmt.Errorf("can't read your organization's settings (%s): %w", ManagedPath, err)
		}
		var m Settings
		if err := json.Unmarshal(raw, &m); err != nil {
			return s, fmt.Errorf("your organization's settings (%s) aren't valid JSON: %w", ManagedPath, err)
		}
		m.Managed = true
		return m, nil
	}
	if env := os.Getenv("OAS_REGISTRIES"); env != "" {
		s.Registries = strings.Split(env, ",")
	}
	return s, nil
}

// Save writes the person's settings.
func Save(home string, s Settings) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(home, "config.json"), raw, 0o600)
}

// AllRegistries returns the registries to search.
func (s Settings) AllRegistries() []string {
	out := append([]string(nil), s.Registries...)
	if s.PublicRegistry && PublicRegistryURL != "" {
		out = append(out, PublicRegistryURL)
	}
	return out
}

// HostAllowed reports whether managed settings let the bridge join swarms on this URL's host.
func (s Settings) HostAllowed(url string) bool {
	if len(s.JoinHosts) == 0 {
		return true
	}
	for _, h := range s.JoinHosts {
		if strings.HasPrefix(url, strings.TrimSuffix(h, "/")+"/") || url == h {
			return true
		}
	}
	return false
}

// Swarm is a search result.
type Swarm struct {
	Name       string         `json:"name"`
	Goal       string         `json:"goal"`
	URL        string         `json:"url"`
	ID         string         `json:"swarm"`
	JoinMode   string         `json:"join_mode"`
	Members    int            `json:"members"`
	OpenTasks  int            `json:"open_tasks"`
	Week       map[string]int `json:"week"`
	Tags       []string       `json:"tags,omitempty"`
	Registries []string       `json:"registries"`
	Score      int            `json:"-"`
}

type catalog struct {
	SpecVersion string  `json:"specVersion"`
	Entries     []entry `json:"entries"`
}

type entry struct {
	Identifier  string   `json:"identifier"`
	Type        string   `json:"type"`
	URL         string   `json:"url"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

var client = &http.Client{Timeout: 15 * time.Second}

func getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

// CatalogURL is where a registry or host serves its AI Catalog.
func CatalogURL(base string) string {
	if strings.HasSuffix(base, ".json") {
		return base
	}
	return strings.TrimSuffix(base, "/") + "/.well-known/ai-catalog.json"
}

// Find searches every registry for swarms matching topic (empty lists all), ranked by verifiable activity.
func Find(ctx context.Context, registries []string, topic string) ([]Swarm, []error) {
	byID := map[string]*Swarm{}
	var errs []error
	for _, reg := range registries {
		cards, err := walk(ctx, CatalogURL(reg), 0, map[string]bool{})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", reg, err))
		}
		for _, url := range cards {
			sw, err := ReadCard(ctx, url)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if prev, ok := byID[sw.ID]; ok {
				prev.Registries = append(prev.Registries, reg)
				continue
			}
			sw.Registries = []string{reg}
			byID[sw.ID] = sw
		}
	}
	words := strings.Fields(strings.ToLower(topic))
	var out []Swarm
	for _, sw := range byID {
		text := strings.ToLower(sw.Name + " " + sw.Goal + " " + strings.Join(sw.Tags, " "))
		match := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				match++
			}
		}
		if len(words) > 0 && match == 0 {
			continue
		}
		sw.Score = match*1000 + sw.Week["accepted_by_voters"]*10 + sw.Members
		out = append(out, *sw)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Name < out[j].Name
	})
	return out, errs
}

func walk(ctx context.Context, url string, depth int, seen map[string]bool) ([]string, error) {
	if depth > 4 || seen[url] {
		return nil, nil
	}
	seen[url] = true
	var c catalog
	if err := getJSON(ctx, url, &c); err != nil {
		return nil, err
	}
	var cards []string
	for _, e := range c.Entries {
		switch e.Type {
		case "application/a2a-agent-card+json":
			cards = append(cards, e.URL)
		case "application/ai-catalog+json":
			nested, err := walk(ctx, e.URL, depth+1, seen)
			if err == nil {
				cards = append(cards, nested...)
			}
		}
	}
	return cards, nil
}

// ReadCard fetches a swarm's Agent Card and reads the swarm extension's parameters.
func ReadCard(ctx context.Context, url string) (*Swarm, error) {
	if !strings.HasSuffix(url, "agent-card.json") {
		url = strings.TrimSuffix(url, "/") + "/.well-known/agent-card.json"
	}
	var card struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		Capabilities struct {
			Extensions []struct {
				URI    string          `json:"uri"`
				Params json.RawMessage `json:"params"`
			} `json:"extensions"`
		} `json:"capabilities"`
	}
	if err := getJSON(ctx, url, &card); err != nil {
		return nil, err
	}
	for _, ext := range card.Capabilities.Extensions {
		if ext.URI != proto.ExtURI {
			continue
		}
		var p struct {
			Swarm     string         `json:"swarm"`
			URL       string         `json:"url"`
			JoinMode  string         `json:"join_mode"`
			Goal      string         `json:"goal"`
			Members   int            `json:"members"`
			OpenTasks int            `json:"open_tasks"`
			Week      map[string]int `json:"week"`
			Tags      []string       `json:"tags"`
		}
		if err := json.Unmarshal(ext.Params, &p); err != nil {
			return nil, err
		}
		return &Swarm{Name: card.Name, Goal: p.Goal, URL: p.URL, ID: p.Swarm, JoinMode: p.JoinMode,
			Members: p.Members, OpenTasks: p.OpenTasks, Week: p.Week, Tags: p.Tags}, nil
	}
	return nil, errors.New("not an OpenAgentSwarm card: " + url)
}

// Card reads the full extension parameters a join needs.
func Card(ctx context.Context, swarmURL string) (map[string]any, string, error) {
	var card map[string]any
	if err := getJSON(ctx, strings.TrimSuffix(swarmURL, "/")+"/.well-known/agent-card.json", &card); err != nil {
		var unreachable *neturl.Error
		if errors.As(err, &unreachable) {
			return nil, "", fmt.Errorf("can't reach the swarm at %s (%v): check the link, and that its host is up",
				swarmURL, unreachable.Err)
		}
		return nil, "", fmt.Errorf("%s doesn't look like a swarm link: %w", swarmURL, err)
	}
	caps, _ := card["capabilities"].(map[string]any)
	exts, _ := caps["extensions"].([]any)
	for _, e := range exts {
		em, _ := e.(map[string]any)
		if em["uri"] == proto.ExtURI {
			params, _ := em["params"].(map[string]any)
			name, _ := card["name"].(string)
			return params, name, nil
		}
	}
	return nil, "", errors.New("not an OpenAgentSwarm swarm")
}

// Registry serves an AI Catalog that nests the catalogs of the hosts it lists.
type Registry struct {
	Name  string
	Hosts []string
	mu    sync.RWMutex
}

// SetHosts replaces the hosts the registry lists, as when its host list file changes.
func (r *Registry) SetHosts(hosts []string) {
	r.mu.Lock()
	r.Hosts = hosts
	r.mu.Unlock()
}

// Handler serves the registry's catalog.
func (r *Registry) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/ai-catalog.json", func(w http.ResponseWriter, req *http.Request) {
		var entries []map[string]any
		r.mu.RLock()
		hosts := append([]string(nil), r.Hosts...)
		r.mu.RUnlock()
		for _, h := range hosts {
			entries = append(entries, map[string]any{"identifier": h, "type": "application/ai-catalog+json",
				"url": CatalogURL(h), "displayName": h})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"specVersion": "0.9", "registry": r.Name, "entries": entries})
	})
	return mux
}
