package bridge

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

// checkSandbox wraps a check's command line so it runs under the isolation a headless turn's commands get: no
// network, nothing in deniedDirs readable, and writes only in tree and tmp. It is built from the same parts as the
// harnesses' own sandboxes, Seatbelt on macOS and bubblewrap on Linux, which oas doctor already asks a worker's
// machine for. Where it can't sandbox, it says why and the check doesn't run: as with a headless turn, never
// unsandboxed. With network, as a repository's prepare step runs, it may reach the network; the rest holds. A test
// may replace it.
var checkSandbox = func(argv []string, tree, tmp string, network bool) ([]string, error) {
	switch runtime.GOOS {
	case "darwin":
		return seatbelt(argv, tree, tmp, network)
	case "linux":
		return bubblewrap(argv, tree, tmp, network)
	}
	return nil, fmt.Errorf("a repository's check runs only sandboxed, which this bridge does on macOS and Linux, not "+
		"on %s", runtime.GOOS)
}

// seatbeltProfile allows everything but writes outside the check's folders and reads of what the denied folders hold,
// and seatbelt adds the network's denial for a check; Seatbelt applies the last rule that matches, so the check's own
// folders stay open inside a denied one.
// Their metadata stays readable, so a tool that looks up the folders above its own (git does) can still run: it sees
// that the key files exist, never what's in them, nor what a folder lists.
const seatbeltProfile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "TREE")) (subpath (param "TMP")) (literal "/dev/null") (literal "/dev/zero")
  (literal "/dev/dtracehelper") (regex #"^/dev/tty") (regex #"^/dev/fd/"))
`

func seatbelt(argv []string, tree, tmp string, network bool) ([]string, error) {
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
	for i, d := range deniedDirs() {
		name := fmt.Sprintf("DENY%d", i)
		args = append(args, "-D", name+"="+realPath(d))
		profile += fmt.Sprintf("(deny file-read-data file-read-xattr (subpath (param %q)))\n", name)
	}
	profile += `(allow file-read* file-read-data file-read-xattr (subpath (param "TREE")) (subpath (param "TMP")))` +
		"\n"
	return append(append([]string{bin}, args...), append([]string{"-p", profile, "--"}, argv...)...), nil
}

func bubblewrap(argv []string, tree, tmp string, network bool) ([]string, error) {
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
	for _, d := range deniedDirs() {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			args = append(args, "--tmpfs", realPath(d))
		}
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
