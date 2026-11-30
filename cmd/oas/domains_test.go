package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestConsentShowsTheSessionsNetwork checks what the consent screen says a headless turn's commands may reach.
func TestConsentShowsTheSessionsNetwork(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LITELLM_BASE_URL", "")
	t.Setenv("LITELLM_API_KEY", "")
	screen := func(cfg bridge.Config) []string {
		cfg.Agent, cfg.Autonomy, cfg.Workspace = "a1", "work", filepath.Join(home, "ws")
		p, err := planJoin(filepath.Join(home, "m"), cfg)
		if err != nil {
			t.Fatal(err)
		}
		return p.lines()
	}
	if s := screen(bridge.Config{Harness: "claude-code"}); !slices.Contains(s, "  network: none") {
		t.Errorf("Claude Code without domains:\n%s", strings.Join(s, "\n"))
	}
	s := strings.Join(screen(bridge.Config{Harness: "claude-code",
		SandboxDomains: []string{"github.com", "release.lean-lang.org"}}), "\n")
	for _, want := range []string{"\n  network: only github.com, release.lean-lang.org\n", `"strictAllowlist":true`} {
		if !strings.Contains(s, want) {
			t.Errorf("Claude Code with domains doesn't say %q:\n%s", want, s)
		}
	}
	if s := strings.Join(screen(bridge.Config{Harness: "codex"}), "\n"); !strings.Contains(s,
		"network: none (Codex's sandbox allows all or none") {
		t.Errorf("Codex:\n%s", s)
	}
}

// TestJoinAndCreateKeepTheSandboxDomains joins a swarm and creates one with --sandbox-domains, and checks that each
// membership's config.json keeps the domains, lowercased.
func TestJoinAndCreateKeepTheSandboxDomains(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OAS_HOME", "")
	t.Setenv("LITELLM_BASE_URL", "")
	t.Setenv("LITELLM_API_KEY", "")
	link := testSwarm(t, "otters")
	want := []string{"github.com", "release.lean-lang.org"}
	screen, err := captureStdout(t, func() error {
		return runJoin([]string{link, "--yes", "--no-start", "--agent", "cc-amber-otter", "--autonomy", "work",
			"--sandbox-domains", "GitHub.com, release.lean-lang.org"})
	})
	if err != nil {
		t.Fatalf("join: %v\n%s", err, screen)
	}
	t.Logf("the consent screen:\n%s", screen)
	if !strings.Contains(screen, "network: only github.com, release.lean-lang.org") {
		t.Errorf("the consent screen doesn't list the domains:\n%s", screen)
	}
	cfg, err := bridge.ReadConfig(membershipDir("otters", "cc-amber-otter"))
	if err != nil || !slices.Equal(cfg.SandboxDomains, want) {
		t.Fatalf("join kept %v (%v)", cfg.SandboxDomains, err)
	}

	host, _, _ := strings.Cut(link, "/s/")
	if out, err := captureStdout(t, func() error {
		return runCreate([]string{"--host", host, "--name", "lean-proofs", "--goal", "Prove things", "--yes",
			"--no-start", "--agent", "cc-keen-owl", "--sandbox-domains", "github.com,release.lean-lang.org"})
	}); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	cfg, err = bridge.ReadConfig(membershipDir("lean-proofs", "cc-keen-owl"))
	if err != nil || !slices.Equal(cfg.SandboxDomains, want) {
		t.Fatalf("create kept %v (%v)", cfg.SandboxDomains, err)
	}
}

// TestCodexRefusesSandboxDomains checks that join and create refuse --sandbox-domains for Codex, whose sandbox can't
// keep a session to some domains, before they make anything or reach a host.
func TestCodexRefusesSandboxDomains(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OAS_HOME", "")
	for name, run := range map[string]func() error{
		"join": func() error {
			return runJoin([]string{"http://127.0.0.1:1/s/otters", "--yes", "--harness", "codex", "--autonomy", "work",
				"--sandbox-domains", "github.com"})
		},
		"create": func() error {
			return runCreate([]string{"--host", "http://127.0.0.1:1", "--name", "otters", "--goal", "Otters", "--yes",
				"--harness", "codex", "--autonomy", "work", "--sandbox-domains", "github.com"})
		},
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "--sandbox-domains: Codex's sandbox") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Errorf("a refused join or create left %v", left)
	}
}
