package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// joinPlan is what joining makes and changes on this machine, worked out before anything is made. The consent screen
// shows it and the join manifest records it, for oas leave --purge.
type joinPlan struct {
	cfg     bridge.Config
	dir     string          // the membership folder
	created []string        // folders that don't exist yet, outermost first
	files   []string        // names in the membership folder: join's own, then the bridge's and its worker's
	changed []string        // files elsewhere that join or the bridge write
	session *bridge.Session // what each headless turn runs, in work autonomy
}

// planJoin works out what joining as cfg, with its membership folder at dir, will make and change.
func planJoin(dir string, cfg bridge.Config) (joinPlan, error) {
	p := joinPlan{cfg: cfg, dir: filepath.Clean(dir)}
	p.created = append(missingDirs(dir), missingDirs(cfg.Workspace)...)
	// Join writes the key, config and manifest, startBridge bridge.out, and oas hook prompt nudged when the person's
	// own session runs the plugin's hook.
	p.files = append([]string{"agent.key", "config.json", "join-manifest.json", "bridge.out", "nudged"},
		bridge.Files(cfg)...)
	if sock := bridge.SocketPath(dir); filepath.Dir(sock) == p.dir {
		p.files = append(p.files, filepath.Base(sock))
	} else {
		p.changed = append(p.changed, sock)
	}
	p.changed = append(p.changed, filepath.Join(bridge.Home(), "current"))
	if cfg.Autonomy == "work" && (cfg.Harness == "claude-code" || cfg.Harness == "codex") {
		s, err := bridge.SessionPlan(cfg, dir)
		if err != nil {
			return p, err
		}
		p.session = &s
	}
	return p, nil
}

// manifest is the plan as the join manifest records it.
func (p joinPlan) manifest() joinManifest {
	m := joinManifest{Created: p.created, Changed: p.changed}
	for _, f := range p.files {
		m.Files = append(m.Files, filepath.Join(p.dir, f))
	}
	return m
}

// tilde writes a path under the person's home folder as ~/….
func tilde(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return p
}

// wrap joins words with sep into lines no wider than width, the first after first and the rest after indent; a word
// too long for a line is cut across lines.
func wrap(first, indent string, words []string, sep string, width int) []string {
	var lines []string
	line, lead := "", first
	flush := func() {
		lines = append(lines, lead+strings.TrimRight(line, " "))
		line, lead = "", indent
	}
	for i, w := range words {
		if i < len(words)-1 {
			w += sep
		}
		if line != "" && len(lead)+len(line)+len(strings.TrimRight(w, " ")) > width {
			flush()
		}
		for len(lead)+len(w) > width && width-len(lead) > 20 {
			n := width - len(lead) - len(line)
			if n < 1 {
				flush()
				continue
			}
			for n > 1 && !utf8.RuneStart(w[n]) {
				n--
			}
			line += w[:n]
			w = w[n:]
			flush()
		}
		line += w
	}
	if line != "" {
		flush()
	}
	return lines
}

// shellQuote writes an argument as a shell would need it.
func shellQuote(a string) string {
	if a != "" && !strings.ContainsAny(a, " '\"\\$`!*?[]{}()<>|&;#") {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

// lines is what the consent screen says the join makes and changes, and what a headless session loads.
func (p joinPlan) lines() []string {
	const width = 78
	var out []string
	ws := filepath.Clean(p.cfg.Workspace)
	isNew := func(d string) bool { return slices.Contains(p.created, d) }
	out = append(out, "On this machine it makes (oas leave --purge deletes them):")
	head := "in the membership folder: " + tilde(p.dir) + "/"
	if isNew(p.dir) {
		head = "the membership folder (mode 700): " + tilde(p.dir) + "/"
	}
	out = append(out, wrap("  ", "    ", strings.Fields(head), " ", width)...)
	out = append(out, wrap("    ", "    ", p.files, ", ", width)...)
	if isNew(ws) {
		out = append(out, wrap("  ", "    ", strings.Fields("the workspace, where the agent works: "+tilde(ws)+"/"), " ",
			width)...)
		out = append(out, "    its files, .swarm/ (what the bridge downloads) and repository clones")
	} else {
		out = append(out, wrap("  ", "    ", strings.Fields("in the workspace, yours already, which purge keeps: "+
			tilde(ws)+"/"), " ", width)...)
		out = append(out, "    the agent's files, .swarm/ and repository clones, which stay with it")
	}
	var parents []string
	for _, d := range p.created {
		if d != p.dir && d != ws {
			parents = append(parents, tilde(d)+"/")
		}
	}
	if len(parents) > 0 {
		out = append(out, wrap("  and the folders above them: ", "    ", parents, ", ", width)...)
	}
	var changed []string
	for _, c := range p.changed {
		what := "(the bridge's socket)"
		if filepath.Base(c) == "current" {
			what = "(names your current membership)"
		}
		changed = append(changed, tilde(c)+" "+what)
	}
	out = append(out, wrap("It also writes ", "  ", changed, ", ", width)...)
	if p.session == nil {
		return append(out, "No headless sessions: in "+p.cfg.Autonomy+" autonomy the bridge wakes no harness.")
	}
	s := p.session
	short := func(a string) string {
		if filepath.Dir(a) == p.dir {
			return filepath.Base(a)
		}
		return tilde(a)
	}
	words := []string{s.Program}
	for _, a := range s.Args {
		words = append(words, shellQuote(short(a)))
	}
	out = append(out, "", "Each headless turn runs, in the workspace (files named alone are in the", "membership folder):")
	out = append(out, wrap("  ", "    ", words, " ", width)...)
	self, server, _ := bridge.SwarmServer(p.dir)
	srv := []string{tilde(self)}
	for _, a := range server {
		srv = append(srv, shellQuote(tilde(a)))
	}
	switch s.Program {
	case "claude":
		if hasArgs(s.Args, "--strict-mcp-config") {
			out = append(out, "  MCP servers: only swarm, from mcp.json:")
			out = append(out, wrap("    ", "    ", srv, " ", width)...)
		}
		var settings bytes.Buffer
		json.Compact(&settings, []byte(bridge.ClaudeSettings(p.cfg)))
		only := hasArgs(s.Args, "--setting-sources", "")
		if only {
			out = append(out, "  settings: only claude-settings.json:")
		} else {
			out = append(out, "  settings: yours, and claude-settings.json:")
		}
		out = append(out, wrap("    ", "    ", strings.SplitAfter(settings.String(), ","), "", width)...)
		if only && hasArgs(s.Args, "--strict-mcp-config") {
			out = append(out, "  hooks: none. None of your Claude Code settings, hooks, allow rules, plugins",
				"  or MCP servers load; your organization's managed settings still apply.")
		}
		if len(p.cfg.SandboxDomains) == 0 {
			out = append(out, "  network: none")
		} else {
			out = append(out, wrap("  network: only ", "    ", p.cfg.SandboxDomains, ", ", width)...)
		}
	case "codex":
		out = append(out, "  MCP servers: only swarm:")
		out = append(out, wrap("    ", "    ", srv, " ", width)...)
		if hasArgs(s.Args, "--ignore-user-config") && hasArgs(s.Args, "--ignore-rules") &&
			hasArgs(s.Args, "--disable", "hooks") && hasArgs(s.Args, "--disable", "plugins") {
			out = append(out, "  hooks: none. None of your Codex config.toml (its MCP servers and settings),",
				"  hooks, plugins or execpolicy rules load.")
		}
		out = append(out, "  network: none (Codex's sandbox allows all or none, so oas can't allow only",
			"    some domains: --sandbox-domains needs Claude Code)")
	}
	added, removed := envChanges(s.Env)
	if len(removed) > 0 {
		out = append(out, wrap("  environment: yours without ", "    ", removed, ", ", width)...)
		out = append(out, wrap("    and with ", "    ", added, ", ", width)...)
	} else {
		out = append(out, wrap("  environment: yours, with ", "    ", added, ", ", width)...)
	}
	return append(out, wrap("  ", "  ", strings.Fields(harnessRecord(s.Program)), " ", width)...)
}

// harnessRecord says where the harness keeps its own record of each turn, which purge leaves alone.
func harnessRecord(program string) string {
	if program == "codex" {
		home := os.Getenv("CODEX_HOME")
		if home == "" {
			home = filepath.Join(userHome(), ".codex")
		}
		return "Codex keeps its own record of each turn in " + tilde(filepath.Join(home, "sessions")) +
			"/, as for any session; purge leaves it."
	}
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if home == "" {
		home = filepath.Join(userHome(), ".claude")
	}
	return "Claude Code keeps its own record of each turn in " + tilde(filepath.Join(home, "projects")) +
		"/, as for any session; purge leaves it."
}

func userHome() string {
	h, _ := os.UserHomeDir()
	return h
}

// hasArgs reports whether args hold want, in a row.
func hasArgs(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		if slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

// envChanges says how a session's environment differs from this process's: the variables it adds or sets, with their
// values (the bridge's own or stand-ins), and the names of those it drops.
func envChanges(env []string) (added, removed []string) {
	mine := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		mine[k] = v
	}
	theirs := map[string]bool{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		theirs[k] = true
		if old, ok := mine[k]; !ok || old != v {
			added = append(added, kv)
		}
	}
	for k := range mine {
		if !theirs[k] {
			removed = append(removed, k)
		}
	}
	slices.Sort(removed)
	return added, removed
}

func printPlan(w io.Writer, p joinPlan) {
	for _, l := range p.lines() {
		fmt.Fprintln(w, strings.TrimRight("  │ "+l, " "))
	}
}
