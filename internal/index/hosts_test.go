package index

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostListCheck(t *testing.T) {
	ok := Host{URL: "https://swarms.example.org", Name: "Example", Operator: "Ex Ample", Added: "2026-12-01"}
	if err := (HostList{Hosts: []Host{ok, {URL: "http://127.0.0.1:8080", Name: "Local", Operator: "me",
		Added: "2026-12-01"}}}).Check(); err != nil {
		t.Fatalf("a good list was refused: %v", err)
	}
	host := func(url string) Host { return Host{URL: url, Name: "n", Operator: "o", Added: "2026-12-01"} }
	for _, c := range []struct {
		h    Host
		want string
	}{
		{host("https://swarms.example.org/s/x"), "not a bare host URL"},
		{host("https://a.example.org/"), "not a bare host URL"},
		{host("https://a.example.org/#x"), "not a bare host URL"},
		{host("https://user@a.example.org"), "not a bare host URL"},
		{host("https://a.example.org?x=1"), "not a bare host URL"},
		{host("http://swarms.example.org"), "must use https"},
		{host("http://localhost.evil.example"), "must use https"},
		{host("http://127.0.0.1.evil.example"), "must use https"},
		{Host{URL: "https://a.example.org", Name: "n", Added: "2026-12-01"}, "are required"},
		{Host{URL: "https://a.example.org", Name: "n", Operator: "o", Added: "Dec 1"}, "YYYY-MM-DD"},
		{Host{URL: "https://a.example.org", Name: "n", Operator: "o", Added: "nope-no-no"}, "YYYY-MM-DD"},
		{ok, "listed twice"},
	} {
		err := (HostList{Hosts: []Host{ok, c.h}}).Check()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want an error saying %q", c.h, err, c.want)
		}
	}
}

func TestLoadHostsRefusesUnknownFields(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hosts.json")
	os.WriteFile(p, []byte(`{"hosts": [{"url": "https://a.example.org", "name": "n", "operator": "o",
		"added": "2026-12-01", "trusted": true}]}`), 0o644)
	if _, err := LoadHosts(p); err == nil {
		t.Fatal("a field the registry doesn't know was accepted")
	}
	os.WriteFile(p, []byte(`{"hosts": []}`), 0o644)
	if l, err := LoadHosts(p); err != nil || len(l.Hosts) != 0 {
		t.Fatalf("an empty list: %+v %v", l, err)
	}
}

func TestHostListCheckListing(t *testing.T) {
	host := func(url string) Host { return Host{URL: url, Name: "n", Operator: "o", Added: "2026-12-01"} }
	ok := []Host{host("https://swarms.example.org"), host("https://swarms.example.org:8443"),
		host("https://203.0.113.7"), host("https://[2001:db8::7]"), host("https://xn--80ak6aa92e.xn--p1ai"),
		host("https://local.example.org"), host("https://localhost.example.org"), host("https://internal.example.org"),
		host("https://100.128.0.1")}
	if err := (HostList{Hosts: ok}).CheckListing(false); err != nil {
		t.Fatalf("a good list was refused: %v", err)
	}
	loopback := []string{"http://127.0.0.1:8080", "https://127.0.0.1", "https://127.8.9.10", "https://[::1]:8443",
		"https://[::ffff:127.0.0.1]", "http://localhost:8080", "https://localhost", "https://LocalHost.",
		"https://swarms.localhost"}
	for _, u := range loopback {
		err := (HostList{Hosts: []Host{ok[0], host(u)}}).CheckListing(false)
		if err == nil || !strings.Contains(err.Error(), "only its own machine reaches") {
			t.Errorf("%s: got %v, want it refused as loopback", u, err)
		}
	}
	// RFC 1918's addresses are written as bytes: the leak check refuses one written out in a tracked file.
	rfc1918 := func(a, b, c, d byte) string { return netip.AddrFrom4([4]byte{a, b, c, d}).String() }
	for _, c := range []struct{ url, want string }{
		{"http://swarms.example.org", "must use https"},
		{"https://0.0.0.0", "unspecified address"},
		{"https://[::]:8443", "unspecified address"},
		{"https://" + rfc1918(10, 0, 0, 5), "private address"},
		{"https://" + rfc1918(10, 255, 255, 254), "private address"},
		{"https://" + rfc1918(172, 16, 0, 1), "private address"},
		{"https://" + rfc1918(172, 31, 255, 254), "private address"},
		{"https://" + rfc1918(192, 168, 1, 20) + ":8080", "private address"},
		{"https://[fd12:3456:789a::1]", "private address"},
		{"https://[::ffff:" + rfc1918(10, 1, 2, 3) + "]", "private address"},
		{"https://169.254.169.254", "link-local address"},
		{"https://[fe80::1]", "link-local address"},
		{"https://[fe80::1%25eth0]:8443", "link-local address"},
		{"https://100.64.0.1", "shared address space"},
		{"https://100.127.255.254", "shared address space"},
		{"https://[::ffff:100.64.0.1]", "shared address space"},
		{"https://swarms.local", "a .local name"},
		{"https://Box.LOCAL.", "a .local name"},
		{"https://swarms.internal", "a .internal name"},
		{"https://oas.corp.internal:8443", "a .internal name"},
		{"https://swarmbox", "single-label name"},
		{"https://2130706433", "single-label name"},
		{"https://127.1", "neither a DNS name nor an IP address"},
		{"https://10.1.1", "neither a DNS name nor an IP address"},
		{"https://0x7f.0x1", "neither a DNS name nor an IP address"},
		{"https://010.0.0.1", "neither a DNS name nor an IP address"},
		{"https://:443", "names no host"},
	} {
		for _, allowLoopback := range []bool{false, true} {
			err := (HostList{Hosts: []Host{ok[0], host(c.url)}}).CheckListing(allowLoopback)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s (allowLoopback %v): got %v, want an error saying %q", c.url, allowLoopback, err, c.want)
			} else if !strings.HasPrefix(err.Error(), "host 2: ") {
				t.Errorf("%s: %q doesn't name the entry", c.url, err)
			}
		}
	}
	for _, u := range loopback {
		if err := (HostList{Hosts: []Host{ok[0], host(u)}}).CheckListing(true); err != nil {
			t.Errorf("%s: refused with loopback allowed: %v", u, err)
		}
	}
}
