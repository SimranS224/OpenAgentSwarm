package bridge

import (
	"os"
	"slices"
	"strings"
	"sync"
)

// The bridge's environment holds the person's secrets: the model endpoint's key, a forge's token, whatever else their
// shell exports. On macOS any program of theirs, a check included, reads the environment another started with
// (KERN_PROCARGS2, as ps -E does) unless that one is Apple's or hardened, and Homebrew's git, node or python aren't;
// no Seatbelt rule closes it. So oas bridge takes its environment into memory as it starts (HideEnvironment), and
// starts every program with only the variables that program needs (childEnv): a check scanning the processes that
// start beside it finds none of the bridge's secrets.

// plainEnv are the variables any program the bridge starts gets, with every LC_ one: where things are and how text
// reads, which the system's libraries, git and toolchains look up, none of it a secret.
var plainEnv = []string{"HOME", "LANG", "LOGNAME", "PATH", "SHELL", "TERM", "TMPDIR", "TZ", "USER",
	"__CF_USER_TEXT_ENCODING", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "XDG_STATE_HOME"}

// toolEnv are where the toolchains live, which the bridge reads to open them to a check (toolchainRoots), go env
// takes, and a headless turn's builds use.
var toolEnv = []string{"GOROOT", "GOPATH", "GOMODCACHE", "GOENV", "GOTOOLCHAIN", "GOFLAGS", "ELAN_HOME", "CARGO_HOME",
	"RUSTUP_HOME", "NVM_DIR"}

// netEnv are how a program reaches the network from this machine: a proxy, whose address may hold a password, and the
// certificates to trust. The bridge's own connections and a headless turn's harness use them; a check, which has no
// network, never gets them.
var netEnv = []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "all_proxy",
	"no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS"}

// netSecret reports whether a proxy the bridge's environment names (netEnv) holds a password, as
// http://user:password@proxy does: a headless turn's harness then starts with it, so no check may run beside the turn.
func netSecret() bool {
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		if strings.Contains(getenv(name), "@") {
			return true
		}
	}
	return false
}

// harnessDirs are where the harnesses keep their configuration and logins.
var harnessDirs = []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME"}

// signInEnv are the variables a harness signs in with when the bridge has no model proxy to give it (modelKeyVars,
// and Claude Code's Bedrock and Vertex settings). A headless turn gets them only then.
var signInEnv = append(slices.Clone(modelKeyVars), "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
	"ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "ANTHROPIC_VERTEX_PROJECT_ID", "CLOUD_ML_REGION", "AWS_PROFILE",
	"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
	"AWS_BEARER_TOKEN_BEDROCK", "GOOGLE_APPLICATION_CREDENTIALS")

// forgeEnv are what a push to a forge signs in with (RepoExport): an SSH agent, an askpass program, a forge's token.
var forgeEnv = []string{"SSH_AUTH_SOCK", "SSH_AGENT_PID", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS", "SSH_ASKPASS",
	"GH_TOKEN", "GITHUB_TOKEN", "GH_HOST", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

// ownEnv are the rest of what the bridge's own code, Go's runtime and resolver look up in its environment, with every
// OAS_ variable.
var ownEnv = []string{"GODEBUG", "GOMAXPROCS", "GOTRACEBACK", "LOCALDOMAIN", "RES_OPTIONS", "HOSTALIASES"}

var bridgeEnv struct {
	sync.Mutex
	vars []string // the environment as it started, once HideEnvironment has run
}

// HideEnvironment takes the bridge's environment into memory, leaves in the process's own only what the bridge and
// what it starts look up (plainEnv, toolEnv, netEnv, harnessDirs, ownEnv and OAS_), so that nothing it starts without
// an environment of its own inherits a secret, and blanks the copy the kernel keeps (hideStartingEnvironment). oas
// bridge calls it as it starts; the variables it unset stay readable through environ and getenv. A copy it can't blank
// refuses every check (seatbelt).
func HideEnvironment() {
	bridgeEnv.Lock()
	if bridgeEnv.vars == nil {
		bridgeEnv.vars = os.Environ()
	}
	vars := bridgeEnv.vars
	bridgeEnv.Unlock()
	for _, kv := range vars {
		if name, _, _ := strings.Cut(kv, "="); !bridgeKeeps(name) {
			os.Unsetenv(name)
		}
	}
	hideStartingEnvironment()
}

// HideStartingEnvironment blanks the values of this process's starting environment but the plain ones, in the copy
// macOS keeps for ps, where any program of the person's, a check included, could read them; it does nothing off
// macOS. Every oas command calls it as it starts.
func HideStartingEnvironment() error { return hideStartingEnvironment() }

// bridgeKeeps reports whether HideEnvironment leaves name in the process's environment.
func bridgeKeeps(name string) bool {
	return plain(name) || strings.HasPrefix(name, "OAS_") || slices.Contains(toolEnv, name) ||
		slices.Contains(netEnv, name) || slices.Contains(harnessDirs, name) || slices.Contains(ownEnv, name)
}

// plain reports whether every program the bridge starts gets name.
func plain(name string) bool {
	return slices.Contains(plainEnv, name) || strings.HasPrefix(name, "LC_")
}

// environ is the bridge's environment as it started, as os.Environ gives it, before or after HideEnvironment.
func environ() []string {
	bridgeEnv.Lock()
	defer bridgeEnv.Unlock()
	if bridgeEnv.vars != nil {
		return slices.Clone(bridgeEnv.vars)
	}
	return os.Environ()
}

// getenv is a variable of the bridge's environment as it started, before or after HideEnvironment.
func getenv(name string) string {
	var v string
	for _, kv := range environ() {
		if k, val, ok := strings.Cut(kv, "="); ok && k == name {
			v = val
		}
	}
	return v
}

// childEnv is the environment of a program the bridge starts: the bridge's plain variables and those names, then
// extra, which overrides them.
func childEnv(names []string, extra ...string) []string {
	var env []string
	for _, kv := range environ() {
		if name, _, _ := strings.Cut(kv, "="); plain(name) || slices.Contains(names, name) {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}
