package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagedSettingsFailClosed(t *testing.T) {
	dir := t.TempDir()
	old := ManagedPath
	defer func() { ManagedPath = old }()
	ManagedPath = filepath.Join(dir, "managed.json")

	os.WriteFile(ManagedPath, []byte(`{"registries": ["https://r.example"], "join_hosts": ["https://h.example"],}`), 0o644)
	if _, err := Load(dir); err == nil {
		t.Fatal("a managed file with a syntax error must be an error, not ignored")
	}
	os.WriteFile(ManagedPath, []byte(`{"registries": ["https://r.example"], "join_hosts": ["https://h.example"]}`), 0o644)
	t.Setenv("OAS_REGISTRIES", "https://other.example")
	s, err := Load(dir)
	if err != nil || !s.Managed || len(s.Registries) != 1 || s.Registries[0] != "https://r.example" {
		t.Fatalf("managed settings must win over the environment: %+v %v", s, err)
	}
	if s.HostAllowed("https://evil.example/s/x") || !s.HostAllowed("https://h.example/s/x") {
		t.Fatal("join_hosts not enforced")
	}
}
