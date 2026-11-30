package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestSessionSettingsAllowOnlyTheDomains checks the settings file a Claude Code turn runs with: without domains it
// is, byte for byte, the file earlier releases wrote, whose sandbox gives commands no network; with domains it adds
// only the sandbox's network allowlist, strict, and changes nothing else.
func TestSessionSettingsAllowOnlyTheDomains(t *testing.T) {
	t.Setenv("OAS_HOME", "")
	const before = `{
  "sandbox": {"enabled": true, "failIfUnavailable": true, "autoAllowBashIfSandboxed": true, "allowUnsandboxedCommands": false},
  "permissions": {"deny": ["Read(~/.openagentswarm/**)", "Read(~/.ssh/**)", "Read(~/.aws/**)"]}
}`
	written := func(cfg Config) string {
		dir := t.TempDir()
		if err := writeSessionFiles(cfg, dir); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "claude-settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	cfg := Config{Agent: "a1", Harness: "claude-code", Autonomy: "work"}
	if got := written(cfg); got != before {
		t.Fatalf("without domains the settings changed:\n%s", got)
	}

	cfg.SandboxDomains = []string{"github.com", "release.lean-lang.org", "*.githubusercontent.com"}
	var got, want map[string]any
	if err := json.Unmarshal([]byte(written(cfg)), &got); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(before), &want)
	sandbox := got["sandbox"].(map[string]any)
	network, _ := json.Marshal(sandbox["network"])
	if string(network) != `{"allowedDomains":["github.com","release.lean-lang.org","*.githubusercontent.com"],`+
		`"strictAllowlist":true}` {
		t.Fatalf("the sandbox's network: %s", network)
	}
	delete(sandbox, "network")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the domains changed more than the network:\n%v\nwant\n%v", got, want)
	}
}

func TestSandboxDomainsAreChecked(t *testing.T) {
	for _, d := range []string{"github.com", "release.lean-lang.org", "*.githubusercontent.com", "localhost",
		"xn--bcher-kva.example"} {
		if err := CheckSandboxDomains("claude-code", []string{d}); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for _, d := range []string{"", "*", "*.", "**.example.com", "*example.com", "a.*.example.com", "https://github.com",
		"github.com/lean", "github.com:443", "GitHub.com", "-github.com", "github-.com", "a..b", ".github.com",
		"github.com.", "git hub.com", `github.com","*`, strings.Repeat("a", 64) + ".com"} {
		if err := CheckSandboxDomains("claude-code", []string{"github.com", d}); err == nil {
			t.Errorf("%q passed as a domain", d)
		}
	}
	if err := CheckSandboxDomains("codex", nil); err != nil {
		t.Errorf("Codex without domains: %v", err)
	}
	if err := CheckSandboxDomains("codex", []string{"github.com"}); err == nil || !strings.Contains(err.Error(), "Codex") {
		t.Errorf("Codex with domains: %v", err)
	}
	if err := CheckSandboxDomains("none", []string{"github.com"}); err == nil {
		t.Error("no harness with domains passed")
	}
}

// TestATurnRefusesDomainsItCantKeep checks a membership whose config.json was edited by hand: a Codex turn, or a
// Claude Code turn with something that isn't a domain, refuses to start rather than run with more network or none.
func TestATurnRefusesDomainsItCantKeep(t *testing.T) {
	dir := t.TempDir()
	for _, cfg := range []Config{
		{Harness: "codex", Autonomy: "work", Workspace: dir, SandboxDomains: []string{"github.com"}},
		{Harness: "claude-code", Autonomy: "work", Workspace: dir, SandboxDomains: []string{"*"}},
	} {
		if _, err := sessionCommand(cfg, dir, "hi", nil); err == nil || !strings.Contains(err.Error(), "sandbox_domains") {
			t.Errorf("%s with %v: %v", cfg.Harness, cfg.SandboxDomains, err)
		}
	}
	cfg := Config{Harness: "claude-code", Autonomy: "work", Workspace: dir}
	plain, err := sessionCommand(cfg, dir, "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.SandboxDomains = []string{"github.com"}
	allowed, err := sessionCommand(cfg, dir, "hi", nil)
	if err != nil || !reflect.DeepEqual(plain, allowed) {
		t.Fatalf("the domains changed the command line, not only its settings file (%v):\n%q\n%q", err, plain.Args,
			allowed.Args)
	}
}

// With OAS_HOME away from ~/.openagentswarm, the session's settings also deny reads of that folder, which holds every
// membership's key, by its absolute path.
func TestSessionSettingsDenyACustomHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "oas home")
	t.Setenv("OAS_HOME", home)
	var got struct {
		Permissions struct{ Deny []string }
	}
	if err := json.Unmarshal([]byte(ClaudeSettings(Config{Harness: "claude-code"})), &got); err != nil {
		t.Fatal(err)
	}
	want := "Read(/" + filepath.ToSlash(home) + "/**)"
	if len(got.Permissions.Deny) != 4 || got.Permissions.Deny[3] != want {
		t.Fatalf("deny rules with OAS_HOME=%s: %q, want %q last", home, got.Permissions.Deny, want)
	}
	if !strings.HasPrefix(want, "Read(//") {
		t.Fatalf("an absolute path in a rule takes a leading //: %s", want)
	}
}
