package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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

// credentialPaths are the files and folders under the person's home that hold credentials, or what they typed: the
// memberships' keys, SSH, the clouds', GitHub's, the agents' and the clusters' logins, package registries' and
// databases' passwords, secret stores, browsers' profiles and keyrings, and shell histories. Nothing a check runs reads
// them, and a repository's check.toml can't open them to it (checkHomeRead), nor ~/Library but a cache there by name.
var credentialPaths = []string{".openagentswarm", ".ssh", ".aws", ".config/gh", ".netrc", ".docker", ".claude",
	".claude.json", ".codex", ".gnupg", ".kube", ".git-credentials", ".config/git/credentials", ".config/gcloud",
	".azure", ".npmrc", ".pypirc", ".cargo/credentials", ".cargo/credentials.toml", ".gradle/gradle.properties",
	".m2/settings.xml", ".terraform.d", ".vault-token",
	".mcp-auth", ".gemini", ".copilot", ".config/github-copilot", ".cursor", ".config/sops", ".password-store",
	".config/op", ".op", ".pgpass", ".my.cnf", ".mylogin.cnf", ".cache/huggingface/token",
	".cache/huggingface/stored_tokens", ".huggingface", ".oci", ".config/doctl", ".config/hub", ".config/glab-cli",
	".minikube", ".tsh", ".pulumi", ".terraformrc", ".s3cfg", ".boto", ".config/rclone", ".wrangler", ".fly",
	".local/share/com.vercel.cli", ".gem/credentials", ".config/pip", ".pip", ".config/pypoetry/auth.toml",
	".composer/auth.json", ".config/composer/auth.json", ".yarnrc", ".yarnrc.yml", ".bundle/config", ".nuget/NuGet",
	".config/NuGet", ".m2/settings-security.xml", ".ivy2/.credentials", ".sbt/.credentials",
	".config/containers/auth.json", ".local/share/keyrings", ".mozilla", ".config/google-chrome", ".config/chromium",
	".config/BraveSoftware", ".config/microsoft-edge",
	".bash_history", ".zsh_history", ".zhistory", ".zsh_sessions", ".sh_history", ".histfile", ".python_history",
	".node_repl_history", ".psql_history", ".mysql_history", ".sqlite_history", ".rediscli_history", ".irb_history",
	".lesshst", ".viminfo", ".local/share/fish", ".local/share/atuin"}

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
		// A trailing ** is the folder and all it holds, which opening the folder gives.
		pat = strings.TrimSuffix(strings.TrimSuffix(pat, "**"), "/")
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

// closedFolder reports whether dir, under home, is a credential folder or a denied one, or lies inside one, or is a
// folder check.toml couldn't open (in ~/Library, say).
func closedFolder(home, dir string) bool {
	if rel, err := filepath.Rel(home, dir); err != nil || checkHomeRead(filepath.ToSlash(rel)) != nil {
		return true
	}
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

// checkReads are the folders and files under home a check with the given read patterns may read, as the trust report
// lists them: from ~, sorted.
func checkReads(read []string) []string {
	home := sandboxHome()
	if home == "" {
		return nil
	}
	var out []string
	for _, p := range homeReads(home, read) {
		if rel, err := filepath.Rel(home, p); err == nil && !slices.Contains(out, "~/"+filepath.ToSlash(rel)) {
			out = append(out, "~/"+filepath.ToSlash(rel))
		}
	}
	slices.Sort(out)
	return out
}

// prepareNetwork is what a prepare step reaches of the network on this machine, as the trust report says.
func prepareNetwork() string {
	switch runtime.GOOS {
	case "darwin":
		return "remote addresses, and a cloud machine's metadata address where there is one; not this machine, " +
			"neither on localhost nor on its own addresses, nor its unix sockets but the resolver's"
	case "linux":
		return "this machine's network as the bridge has it: remote addresses, a cloud machine's metadata address " +
			"where there is one, and this machine's own services on localhost and its abstract unix sockets too"
	}
	return ""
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

// seatbeltProfile closes everything a check doesn't need to build and test: Seatbelt denies what no rule allows, and
// applies the last rule that matches. A check may run programs, and signal and inspect only the processes of its own
// sandbox; read the kernel's facts about the machine that a build, or libSystem as every program starts, asks for,
// never another process's (kern.proc, kern.procargs2, which holds a process's environment); read the system's
// folders, none of the person's (their home, /Volumes, /private/tmp, the user temporary folders under
// /private/var/folders, /Users/Shared), and the null, random and descriptor devices, never a terminal; write only in
// its tree and temporary folder; and use POSIX semaphores, and shared memory under Python's names. It looks up no Mach
// service, and has no bootstrap port to look one up with (machless): not launchd (launchctl), cfprefsd (defaults
// write), the pasteboard, LaunchServices (open) or the keychain. Metadata stays readable, so a tool that looks up the
// folders above its own (git does) can still run: it sees that a file exists, never what's in it, nor what a folder
// lists. seatbelt adds the folders under home the check may read, and the network a prepare step reaches
// (seatbeltNetwork).
const seatbeltProfile = `(version 1)
(deny default)
(allow process-exec process-fork)
(allow signal (target same-sandbox))
(allow process-info* (target same-sandbox))
(allow sysctl-read
  (sysctl-name-prefix "hw.")
  (sysctl-name-prefix "machdep.cpu.")
  (sysctl-name-prefix "sysctl.proc_")
  (sysctl-name "kern.argmax")
  (sysctl-name "kern.bootargs")
  (sysctl-name "kern.boottime")
  (sysctl-name "kern.hostname")
  (sysctl-name "kern.iossupportversion")
  (sysctl-name "kern.ipc.somaxconn")
  (sysctl-name "kern.maxfiles")
  (sysctl-name "kern.maxfilesperproc")
  (sysctl-name "kern.maxproc")
  (sysctl-name "kern.maxprocperuid")
  (sysctl-name "kern.ngroups")
  (sysctl-name "kern.osproductversion")
  (sysctl-name "kern.osrelease")
  (sysctl-name "kern.ostype")
  (sysctl-name "kern.osvariant_status")
  (sysctl-name "kern.osversion")
  (sysctl-name "kern.secure_kernel")
  (sysctl-name "kern.sysv.semmns")
  (sysctl-name "kern.usrstack64")
  (sysctl-name "kern.version")
  (sysctl-name "security.mac.lockdown_mode_state")
  (sysctl-name "vm.loadavg")
  (sysctl-name "vm.pagesize"))
(allow file-read-metadata file-test-existence)
(allow file-map-executable)
(allow file-read*
  (literal "/")
  (subpath "/usr") (subpath "/bin") (subpath "/sbin") (subpath "/System") (subpath "/Library") (subpath "/opt")
  (regex #"^/Applications/Xcode[^/]*\.app(/|$)")
  (subpath "/private/etc") (subpath "/private/var/db/timezone") (subpath "/private/var/db/dyld")
  (subpath "/private/var/select") (literal "/private/var/db/xcode_select_link")
  (literal "/private/var/run/resolv.conf")
  (literal "/dev/null") (literal "/dev/zero") (literal "/dev/random") (literal "/dev/urandom")
  (literal "/dev/dtracehelper") (subpath "/dev/fd"))
(deny file-read* (subpath "/System/Volumes/Data"))
(allow file-write* file-ioctl (literal "/dev/null") (literal "/dev/zero") (literal "/dev/dtracehelper") (subpath "/dev/fd"))
(allow ipc-posix-sem)
(allow ipc-posix-shm* (ipc-posix-name-prefix "/psm_"))
`

// seatbeltNetwork is what a prepare step reaches beyond a check: remote addresses, never this machine's own
// (localhost) nor its unix sockets, but mDNSResponder's, through which libc resolves names; and the services that
// resolving names and checking a TLS certificate ask (the system configuration's DNS settings, trustd).
const seatbeltNetwork = `(allow network-outbound (remote ip "*:*"))
(deny network-outbound (remote ip "localhost:*"))
(allow network-outbound (literal "/private/var/run/mDNSResponder"))
(allow system-socket)
(allow mach-lookup
  (global-name "com.apple.dnssd.service")
  (global-name "com.apple.SystemConfiguration.configd")
  (global-name "com.apple.SystemConfiguration.DNSConfiguration")
  (global-name "com.apple.trustd")
  (global-name "com.apple.trustd.agent"))
`

// machlessArg, as the first argument of a binary that links the bridge, has it run the rest of its arguments with no
// Mach bootstrap port, on macOS (checkmach_darwin.go).
const machlessArg = "-oas-machless-exec"

func seatbelt(argv []string, tree, tmp string, network bool, read []string) ([]string, error) {
	bin, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil, errors.New("sandbox-exec, macOS's sandbox, isn't on PATH")
	}
	if err := hideStartingEnvironment(); err != nil {
		return nil, fmt.Errorf("the bridge can't hide the environment it started with, which a check could read: %w",
			err)
	}
	tree, tmp = realPath(tree), realPath(tmp)
	profile := seatbeltProfile
	if network {
		profile += seatbeltNetwork
	}
	var args []string
	param := func(name, value, rule string) {
		args = append(args, "-D", name+"="+value)
		profile += fmt.Sprintf("(%s file-read* (subpath (param %q)))\n", rule, name)
	}
	if home := sandboxHome(); home != "" {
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
	args = append(args, "-D", "TREE="+tree, "-D", "TMP="+tmp)
	profile += `(allow file-read* file-write* file-ioctl (subpath (param "TREE")) (subpath (param "TMP")))
(allow network-bind network-outbound (subpath (param "TREE")) (subpath (param "TMP")))
`
	argv = append(append([]string{bin}, args...), append([]string{"-p", profile, "--"}, argv...)...)
	if network {
		return argv, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("the bridge can't find its own binary, which starts a check with no Mach bootstrap "+
			"port: %v", err)
	}
	return append([]string{self, machlessArg}, argv...), nil
}

// sharedDirs are the folders on Linux that hold other people's files or the machine's shared ones, which a check's
// sandbox empties: every home folder, the temporary folders that outlive a boot, and where disks are mounted. A
// toolchain Homebrew installed (linuxbrew) is bound back.
var sharedDirs = []string{"/home", "/root", "/var/tmp", "/mnt", "/media"}

// linuxbrew is where Homebrew installs on Linux.
const linuxbrew = "/home/linuxbrew/.linuxbrew"

// bubblewrap builds the same in a mount namespace: the machine's root read-only, with its temporary folders, other
// people's homes and its mounted disks emptied (sharedDirs); the home folder an empty tmpfs with the toolchains and
// what check.toml reads bound into it read-only, any credential among those hidden again, and the check's folders
// bound last. --unshare-all takes a pid namespace, which ends every process the check started when its first one ends,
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
	for _, d := range sharedDirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			args = append(args, "--tmpfs", realPath(d))
		}
	}
	if fi, err := os.Stat(linuxbrew); err == nil && fi.IsDir() {
		args = append(args, "--ro-bind", realPath(linuxbrew), realPath(linuxbrew))
	}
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
