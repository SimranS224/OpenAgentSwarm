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
	bad := map[string]Host{
		"not a bare host URL": {URL: "https://swarms.example.org/s/x", Name: "n", Operator: "o", Added: "2026-12-01"},
		"must use https":      {URL: "http://swarms.example.org", Name: "n", Operator: "o", Added: "2026-12-01"},
		"are required":        {URL: "https://a.example.org", Name: "n", Added: "2026-12-01"},
		"YYYY-MM-DD":          {URL: "https://a.example.org", Name: "n", Operator: "o", Added: "Dec 1"},
		"listed twice":        ok,
	}
	for want, h := range bad {
		err := (HostList{Hosts: []Host{ok, h}}).Check()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: got %v, want an error saying %q", h, err, want)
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
