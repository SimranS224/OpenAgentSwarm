package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// personalDirs are the folders under the person's home that no swarm session may read: every membership's keys, and
// the person's SSH and AWS credentials. A headless turn's settings deny them (ClaudeSettings), and so does the sandbox
// a repository's check runs in.
var personalDirs = []string{".openagentswarm", ".ssh", ".aws"}

// deniedDirs are personalDirs as absolute paths, with OAS_HOME when it moves the memberships elsewhere.
func deniedDirs() []string {
	home, _ := os.UserHomeDir()
	var out []string
	for _, d := range personalDirs {
		out = append(out, filepath.Join(home, d))
	}
	if h, err := filepath.Abs(Home()); err == nil && h != filepath.Join(home, ".openagentswarm") {
		out = append(out, h)
	}
	return out
}

// credentialPaths are the files and folders under the person's home that hold credentials: the memberships' keys,
// SSH, the clouds', GitHub's and the agents' logins, package registries' tokens. Nothing a check runs reads them, and
// a repository's check.toml can't open them to it (checkHomeRead).
var credentialPaths = []string{".openagentswarm", ".ssh", ".aws", ".config/gh", ".netrc", ".docker", ".claude",
	".claude.json", ".codex", ".gnupg", ".kube", ".git-credentials", ".config/git/credentials", ".config/gcloud",
	".azure", ".npmrc", ".pypirc", ".cargo/credentials", ".cargo/credentials.toml", ".gradle/gradle.properties",
	".m2/settings.xml", ".terraform.d", ".vault-token"}

// toolchainDirs are the folders under the person's home a check may read without its check.toml naming them: where
// the usual toolchains and their caches live (Lean's elan, Go's, Rust's, Node's, Python's). Everything else under the
// home folder is closed to a check.
var toolchainDirs = []string{".elan", "go", ".cargo", ".rustup", ".cache/go-build", ".npm", ".nvm", ".pyenv",
	".local/bin", ".local/lib"}

// homeReads are the paths under home a check with the given read patterns may read: the toolchain folders, the
// toolchains' own folders the environment names (toolchainRoots), and what the patterns match there, those that exist.
func homeReads(home string, read []string) []string {
	var out []string
	for _, d := range toolchainDirs {
		if _, err := os.Stat(filepath.Join(home, d)); err == nil {
			out = append(out, filepath.Join(home, d))
		}
	}
	out = append(out, toolchainRoots(home)...)
	for _, pat := range read {
		if checkHomeRead(pat) != nil { // a declaration that parsed can't hold one
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(home, filepath.FromSlash(pat)))
		out = append(out, matches...)
	}
	return out
}

// toolchainRoots are the toolchains' own folders under home that this machine's settings name, read as a check
// starts, so that a toolchain installed outside toolchainDirs runs in it: Go's GOROOT, GOPATH and GOMODCACHE as go
// env reports them (GitHub's macOS runners keep Go under the runner's home), and those Lean's, Rust's and Node's
// variables name. A folder opens only if it lies under home, isn't home itself, and isn't a credential or denied
// folder nor inside one; one that holds such a folder has it closed again, as toolchainDirs do. A PATH entry opens
// nothing: ~/bin's parent is home.
func toolchainRoots(home string) []string {
	dirs := append(goEnv(), os.Getenv("ELAN_HOME"), os.Getenv("CARGO_HOME"), os.Getenv("RUSTUP_HOME"),
		os.Getenv("NVM_DIR"))
	var out []string
	for _, d := range dirs {
		if !filepath.IsAbs(d) { // unset, too
			continue
		}
		d = realPath(d)
		if !strings.HasPrefix(d, home+string(filepath.Separator)) || closedFolder(home, d) {
			continue
		}
		if _, err := os.Stat(d); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// closedFolder reports whether dir, under home, is a credential folder or a denied one, or lies inside one.
func closedFolder(home, dir string) bool {
	closed := deniedDirs()
	for _, c := range credentialPaths {
		closed = append(closed, filepath.Join(home, c))
	}
	for _, c := range closed {
		c = strings.ToLower(realPath(c))
		if d := strings.ToLower(dir); d == c || strings.HasPrefix(d, c+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// goEnv is how toolchainRoots asks this machine's Go for its folders: go env's GOROOT, GOPATH (each of its folders)
// and GOMODCACHE, run from the root folder so no module's go line picks another toolchain, and nothing when there's no
// go on PATH or it doesn't answer within 10 seconds.
func goEnv() []string {
	bin, err := exec.LookPath("go")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "env", "GOROOT", "GOPATH", "GOMODCACHE")
	cmd.Dir = string(filepath.Separator)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dirs = append(dirs, filepath.SplitList(strings.TrimSpace(line))...)
	}
	return dirs
}

// sandboxHome is the person's home folder as the sandbox matches it, or "" when there is none to close.
func sandboxHome() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	if home = realPath(home); home == "/" {
		return ""
	}
	return home
}

// checkSandbox wraps a check's command line so it runs under the isolation a headless turn's commands get, and more:
// no network, nothing under the person's home readable but the toolchain folders and what the repository's
// check.toml reads (never a credential, nor anything in deniedDirs), and writes only in tree and tmp. It is built
// from the same parts as the harnesses' own sandboxes, Seatbelt on macOS and bubblewrap on Linux, which oas doctor
// already asks a worker's machine for. Where it can't sandbox, it says why and the check doesn't run: as with a
// headless turn, never unsandboxed. With network, as a repository's prepare step runs, it may reach the network; the
// rest holds. A test may replace it.
var checkSandbox = func(argv []string, tree, tmp string, network bool, read []string) ([]string, error) {
	switch runtime.GOOS {
	case "darwin":
		return seatbelt(argv, tree, tmp, network, read)
	case "linux":
		return bubblewrap(argv, tree, tmp, network, read)
	}
	return nil, fmt.Errorf("a repository's check runs only sandboxed, which this bridge does on macOS and Linux, not "+
		"on %s", runtime.GOOS)
}

// seatbeltProfile allows everything but writes outside the check's folders, and seatbelt adds the network's denial
// for a check and the reads: Seatbelt applies the last rule that matches, so it closes the home folder, opens the
// toolchains and what check.toml reads, closes the credentials and denied folders again, and opens the check's own
// folders last, which may lie inside a closed one. Metadata stays readable, so a tool that looks up the folders above
// its own (git does) can still run: it sees that a file exists, never what's in it, nor what a folder lists. The
// terminal isn't writable: a check has none (ownGroup), and stdin and stdout are the bridge's pipes.
const seatbeltProfile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "TREE")) (subpath (param "TMP")) (literal "/dev/null") (literal "/dev/zero")
  (literal "/dev/dtracehelper") (regex #"^/dev/fd/"))
`

func seatbelt(argv []string, tree, tmp string, network bool, read []string) ([]string, error) {
	bin, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil, errors.New("sandbox-exec, macOS's sandbox, isn't on PATH")
	}
	tree, tmp = realPath(tree), realPath(tmp)
	profile := seatbeltProfile
	if !network {
		profile += "(deny network*)\n"
	}
	args := []string{"-D", "TREE=" + tree, "-D", "TMP=" + tmp}
	param := func(name, value, rule string) {
		args = append(args, "-D", name+"="+value)
		profile += fmt.Sprintf("(%s file-read-data file-read-xattr (subpath (param %q)))\n", rule, name)
	}
	if home := sandboxHome(); home != "" {
		param("HOME", home, "deny")
		for i, p := range homeReads(home, read) {
			param(fmt.Sprintf("READ%d", i), realPath(p), "allow")
		}
		for i, c := range credentialPaths {
			param(fmt.Sprintf("CRED%d", i), realPath(filepath.Join(home, c)), "deny")
		}
	}
	for i, d := range deniedDirs() {
		param(fmt.Sprintf("DENY%d", i), realPath(d), "deny")
	}
	profile += `(allow file-read* file-read-data file-read-xattr (subpath (param "TREE")) (subpath (param "TMP")))` +
		"\n"
	return append(append([]string{bin}, args...), append([]string{"-p", profile, "--"}, argv...)...), nil
}

// bubblewrap builds the same in a mount namespace: the home folder is an empty tmpfs with the toolchains and what
// check.toml reads bound into it read-only, any credential among those hidden again, and the check's folders bound
// last. --unshare-all takes a pid namespace, which ends every process the check started when its first one ends,
// --die-with-parent ends it with the bridge, and --new-session leaves it no terminal.
func bubblewrap(argv []string, tree, tmp string, network bool, read []string) ([]string, error) {
	bin, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, errors.New("bwrap isn't on PATH: install bubblewrap (apt install bubblewrap on Debian and Ubuntu)")
	}
	// The probe tells a bwrap that can't make its namespaces here (unprivileged user namespaces off) from a check
	// that fails.
	if out, err := exec.Command(bin, "--ro-bind", "/", "/", "--unshare-all", "--", "true").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("bwrap can't sandbox here: %v: %s", err, strings.TrimSpace(string(out)))
	}
	args := []string{bin, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--tmpfs", "/run"}
	hide := func(p string) {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			args = append(args, "--tmpfs", realPath(p))
		} else if err == nil {
			args = append(args, "--ro-bind", "/dev/null", realPath(p))
		}
	}
	home := sandboxHome()
	if fi, err := os.Stat(home); home != "" && err == nil && fi.IsDir() {
		args = append(args, "--tmpfs", home)
		for _, p := range homeReads(home, read) {
			args = append(args, "--ro-bind", realPath(p), realPath(p))
		}
		for _, c := range credentialPaths {
			hide(filepath.Join(home, c))
		}
	}
	for _, d := range deniedDirs() {
		hide(d)
	}
	tree, tmp = realPath(tree), realPath(tmp)
	args = append(args, "--bind", tree, tree, "--bind", tmp, tmp, "--unshare-all", "--die-with-parent",
		"--new-session", "--chdir", tree)
	if network {
		args = append(args, "--share-net")
		// Many distributions keep the resolver's file under /run, which the sandbox replaces.
		if r := realPath("/etc/resolv.conf"); strings.HasPrefix(r, "/run/") {
			args = append(args, "--ro-bind", r, r)
		}
	}
	return append(append(args, "--"), argv...), nil
}

// realPath is p with its symlinks resolved, as the sandboxes match paths, or p when it doesn't exist.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
