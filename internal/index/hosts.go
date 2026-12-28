package index

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/discover"
	"github.com/earakely-scale/OpenAgentSwarm/internal/peernet"
)

// HostList is the public registry's curated list of hosts, kept in registry/hosts.json and changed by pull request.
type HostList struct {
	Hosts []Host `json:"hosts"`
}

// Host is one admitted host.
type Host struct {
	URL      string `json:"url"`
	Name     string `json:"name"`
	Operator string `json:"operator"`
	Added    string `json:"added"`
	Notes    string `json:"notes,omitempty"`
}

// LoadHosts reads and checks a host list.
func LoadHosts(path string) (HostList, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return HostList{}, err
	}
	var l HostList
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return HostList{}, fmt.Errorf("%s: %w", path, err)
	}
	return l, l.Check()
}

// Check validates the list's shape: every host has a bare https URL (http only for a loopback test host), a name, an
// operator and a date added, and no URL appears twice.
func (l HostList) Check() error {
	seen := map[string]bool{}
	for i, h := range l.Hosts {
		u, err := url.Parse(h.URL)
		if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil ||
			strings.HasSuffix(h.URL, "?") || strings.HasSuffix(h.URL, "#") {
			return fmt.Errorf("host %d: %q is not a bare host URL (no path, query, fragment or trailing slash)", i+1, h.URL)
		}
		ip := net.ParseIP(u.Hostname())
		loopback := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
		if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
			return fmt.Errorf("host %d: %q must use https", i+1, h.URL)
		}
		if strings.TrimSpace(h.Name) == "" || strings.TrimSpace(h.Operator) == "" {
			return fmt.Errorf("host %d (%s): name and operator are required", i+1, h.URL)
		}
		if _, err := time.Parse(time.DateOnly, h.Added); err != nil {
			return fmt.Errorf("host %d (%s): added must be a YYYY-MM-DD date", i+1, h.URL)
		}
		key := strings.ToLower(h.URL)
		if seen[key] {
			return fmt.Errorf("host %s is listed twice", h.URL)
		}
		seen[key] = true
	}
	return nil
}

// CheckListing checks the list as the public registry takes it: Check's form, and every host at an https address
// anyone on the internet can reach. A name is judged as written, never resolved: an answer from DNS would make the
// check flaky in CI and would say nothing about the next one. allowLoopback admits a loopback host, over http too, for
// a test on one machine.
func (l HostList) CheckListing(allowLoopback bool) error {
	if err := l.Check(); err != nil {
		return err
	}
	for i, h := range l.Hosts {
		u, _ := url.Parse(h.URL)
		why, loopback := unreachable(u.Hostname())
		if why == "" || loopback && allowLoopback {
			continue
		}
		return fmt.Errorf("host %d: %q %s; a listed host must be reachable from the internet", i+1, h.URL,
			why)
	}
	return nil
}

// sharedSpace is RFC 6598's shared address space, behind carrier-grade NAT and VPNs such as Tailscale.
var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// unreachable says why a URL's host is no address for a public listing, and whether it is a loopback one: an IP address
// by its range, a name by its form and its last label.
func unreachable(host string) (why string, loopback bool) {
	name := strings.TrimSuffix(strings.ToLower(host), ".")
	if name == "" {
		return "names no host", false
	}
	if a, err := netip.ParseAddr(name); err == nil {
		switch a = a.Unmap(); {
		case a.IsLoopback():
			return "is a loopback address, which only its own machine reaches", true
		case a.IsUnspecified():
			return "is the unspecified address, which names no host", false
		case a.IsPrivate():
			return "is a private address (RFC 1918, or an IPv6 unique local address), which the internet doesn't " +
				"route", false
		case a.IsLinkLocalUnicast():
			return "is a link-local address, which reaches only its own network segment", false
		case sharedSpace.Contains(a):
			return "is in the shared address space of carrier-grade NAT and VPNs (RFC 6598), which the internet " +
				"doesn't route", false
		}
		return "", false
	}
	labels := strings.Split(name, ".")
	switch last := labels[len(labels)-1]; {
	case last == "localhost":
		return "is a localhost name, which only its own machine reaches", true
	case last == "local":
		return "is a .local name, which only multicast DNS on its own network resolves", false
	case last == "internal":
		return "is a .internal name, which resolves only on a private network", false
	case len(labels) == 1:
		return "is a single-label name, which public DNS doesn't resolve", false
	case last == "" || last[0] < 'a' || last[0] > 'z':
		return "is neither a DNS name nor an IP address written in full", false
	}
	return "", false
}

// HostStatus is one host the index reads, as /v1/hosts lists it: the registry's entry for it, and how the index's last
// read of its catalog went.
type HostStatus struct {
	URL      string `json:"url"`
	Host     string `json:"host"`
	Name     string `json:"name,omitempty"`
	Operator string `json:"operator,omitempty"`
	Added    string `json:"added,omitempty"`
	Notes    string `json:"notes,omitempty"`
	Read     string `json:"read,omitempty"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Swarms   int    `json:"swarms"`
	Followed int    `json:"followed"`
}

// hostRead is how the index's last read of a host's catalog went: when it ended, and its first error.
type hostRead struct {
	url string
	at  time.Time
	err string
}

// HostStatuses lists the hosts the last discovery read, in the order the index reads them, each with the swarms it
// lists from that host's catalog and follows. A swarm counts as followed once its bridge has read the log's state, as
// its Summary.followed says: a bridge opened since the index started hasn't yet.
func (x *Index) HostStatuses() []HostStatus {
	x.mu.Lock()
	listed := map[string]int{}
	type bridged struct {
		by string
		b  *bridge.Bridge
	}
	var open []bridged
	for _, t := range x.swarms {
		listed[t.listedBy]++
		if t.b != nil {
			open = append(open, bridged{t.listedBy, t.b})
		}
	}
	hosts, entries := x.hosts, x.entries
	x.mu.Unlock()
	followed := map[string]int{}
	for _, o := range open {
		if o.b.Shared().SwarmID != "" {
			followed[o.by]++
		}
	}
	out := []HostStatus{}
	for _, h := range hosts {
		s := HostStatus{URL: h.url, OK: h.err == "", Error: h.err, Swarms: listed[h.url], Followed: followed[h.url],
			Read: h.at.UTC().Format(time.RFC3339)}
		if u, err := url.Parse(h.url); err == nil {
			s.Host = strings.ToLower(u.Host)
		}
		if e, ok := entries[h.url]; ok {
			s.Name, s.Operator, s.Added, s.Notes = e.Name, e.Operator, e.Added, e.Notes
		}
		out = append(out, s)
	}
	return out
}

// URLs lists the hosts' URLs.
func (l HostList) URLs() []string {
	var out []string
	for _, h := range l.Hosts {
		out = append(out, h.URL)
	}
	return out
}

// CheckHostOnline fetches a host's description, catalog and the cards it lists, and checks they answer as a host
// should: every signed card signed by its swarm's host. It returns a warning for each card with no signatures, as a
// host on a release from before card signatures serves. Unless local, it reaches the host at a public address only;
// the cards are fetched as discover fetches, so call discover.PublicOnly first for them too.
func CheckHostOnline(ctx context.Context, hostURL string, local bool) ([]string, error) {
	base := strings.TrimSuffix(hostURL, "/")
	c := peernet.Client(15 * time.Second)
	if local {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	get := func(path string, v any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return err
		}
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s answered %s", path, resp.Status)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
	}
	var info struct {
		Key  string `json:"key"`
		VKey string `json:"vkey"`
		Name string `json:"name"`
	}
	if err := get("/.well-known/oas-host.json", &info); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(info.Key, "did:key:") || info.VKey == "" {
		return nil, fmt.Errorf("its description names no host key")
	}
	var cat struct {
		SpecVersion string `json:"specVersion"`
	}
	if err := get("/.well-known/ai-catalog.json", &cat); err != nil {
		return nil, err
	}
	if cat.SpecVersion == "" {
		return nil, fmt.Errorf("its catalog has no specVersion")
	}
	found, errs := discover.Find(ctx, []string{base}, "")
	if len(errs) > 0 {
		return nil, fmt.Errorf("its catalog lists a swarm whose card doesn't check out: %w", errs[0])
	}
	var warnings []string
	for _, sw := range found {
		if !sw.Signed {
			warnings = append(warnings, fmt.Sprintf("the card of %s (%s) isn't signed: the host runs a release from "+
				"before card signatures", sw.Name, sw.URL))
		}
	}
	return warnings, nil
}
