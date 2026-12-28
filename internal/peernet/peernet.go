// Package peernet makes the HTTP client a public server reaches a swarm's peers with. A swarm's policy names its relay,
// witnesses and standbys by URL, and a server that keeps many swarms calls them where only public addresses make sense.
package peernet

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// reserved are the ranges netip has no name for that the internet doesn't route to a peer: this network, shared address
// space (RFC 6598), protocol assignments, documentation, 6to4 relays, benchmarking and the reserved block; and in IPv6
// the ranges that carry an IPv4 address inside, site-local, discard and documentation.
var reserved = func() (out []netip.Prefix) {
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// Public reports whether a is an address on the public internet, an IPv4 address written as IPv6 taken as IPv4.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// PublicURL reports whether a server at u is one the internet reaches: its host is a public address, or a name of two
// labels or more under no domain kept for private use or tests.
func PublicURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	name := strings.TrimSuffix(strings.ToLower(p.Hostname()), ".")
	if a, err := netip.ParseAddr(name); err == nil {
		return Public(a)
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	switch labels[len(labels)-1] {
	case "localhost", "local", "internal", "test", "example", "invalid":
		return false
	}
	return !strings.HasSuffix(name, ".home.arpa")
}

// Client is an HTTP client that connects to public addresses only. The address is checked as each connection is made,
// after the name resolved, so a redirect or a name that changes its address is held to it too, and a name with several
// addresses is reached at a public one. It uses no proxy, which would make the connection in its place. A timeout of 0
// is none.
func Client(timeout time.Duration) *http.Client { return client(timeout, Public, nil) }

func client(timeout time.Duration, allowed func(netip.Addr) bool, res *net.Resolver) *http.Client {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Resolver: res,
		Control: func(_, address string, _ syscall.RawConn) error {
			at, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if !allowed(at.Addr()) {
				return fmt.Errorf("%s isn't a public address, and this server reaches a swarm's peers at public ones only",
					at.Addr())
			}
			return nil
		}}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy, t.DialContext = nil, d.DialContext
	return &http.Client{Timeout: timeout, Transport: t}
}
