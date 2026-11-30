package index

import (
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
