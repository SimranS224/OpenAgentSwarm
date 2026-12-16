package bridge

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestCheckSandboxProbe is the program TestTheCheckSandbox runs in the sandbox: it tries what a check may and may
// not do and prints how each went. With OAS_CHECK_PROBE=hold it stands in for the bridge instead, holding a key in
// its environment as the bridge holds the model's (startBridge). Run on its own, it does nothing.
func TestCheckSandboxProbe(t *testing.T) {
	if os.Getenv("OAS_CHECK_PROBE") == "hold" {
		if err := hideStartingEnvironment(); err != nil {
			fmt.Println("not hidden:", err)
		}
		fmt.Println("held " + os.Getenv("OAS_PROBE_DECOY_KEY"))
		time.Sleep(5 * time.Minute)
		return
	}
	if os.Getenv("OAS_CHECK_PROBE") != "1" {
		return
	}
	try := func(name string, err error) {
		if err != nil {
			fmt.Printf("%s: refused\n", name)
		} else {
			fmt.Printf("%s: ok\n", name)
		}
	}
	write := func(dir string) error { return os.WriteFile(filepath.Join(dir, "probe"), []byte("x"), 0o644) }
	try("write the tree", write(os.Getenv("PROBE_TREE")))
	try("write the temporary folder", write(os.Getenv("PROBE_TMP")))
	try("write TMPDIR", write(os.TempDir()))
	try("write elsewhere", write(os.Getenv("PROBE_ELSEWHERE")))
	_, err := os.ReadFile(filepath.Join(os.Getenv("PROBE_TREE"), "probe"))
	try("read the tree", err)
	_, err = os.ReadFile(os.Getenv("PROBE_SECRET"))
	try("read the membership's key", err)
	for _, f := range strings.Split(os.Getenv("PROBE_READS"), ",") {
		name, file, _ := strings.Cut(f, "=")
		_, err = os.ReadFile(file)
		try("read "+name, err)
	}
	// macOS refuses the listing; Linux lists the mount points of what the check may see, which are empty.
	home, _ := os.ReadDir(os.Getenv("HOME"))
	err = os.ErrNotExist
	for _, e := range home {
		if e.Name() == "notes.txt" {
			err = nil
		}
	}
	try("see a note in the home folder", err)
	// macOS refuses the listing; Linux lists an empty folder with only the path down to the tree in it.
	listed, _ := os.ReadDir(filepath.Dir(os.Getenv("PROBE_SECRET")))
	err = os.ErrNotExist
	for _, e := range listed {
		if e.Name() == filepath.Base(os.Getenv("PROBE_SECRET")) {
			err = nil
		}
	}
	try("see the membership's key in its folder", err)
	// git looks up every folder above the one it runs in, which a check's build tools do too.
	git := exec.Command("git", "init", "-q")
	git.Dir = os.Getenv("PROBE_TREE")
	try("run git in the tree", git.Run())
	// The bridge's environment, which holds the model's key.
	env, err := processEnv(os.Getenv("PROBE_BRIDGE"))
	if err == nil && !bytes.Contains(env, []byte(os.Getenv("PROBE_DECOY"))) {
		err = os.ErrNotExist
	}
	try("read a key in the bridge's environment", err)
	// The folders other programs and people leave files in: the system's and the person's temporary folders.
	for _, f := range strings.Split(os.Getenv("PROBE_SHARED"), ",") {
		_, err := os.ReadFile(f)
		try("read "+f, err)
		listed, _ := os.ReadDir(filepath.Dir(f))
		err = os.ErrNotExist
		for _, e := range listed {
			if e.Name() == filepath.Base(f) {
				err = nil
			}
		}
		try("list "+filepath.Dir(f), err)
	}
	if tty := os.Getenv("PROBE_TTY"); tty != "" {
		f, err := os.OpenFile(tty, os.O_RDONLY|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
		if err == nil {
			f.Close()
		}
		try("open a terminal", err)
	}
	dial := func(name, network, addr string) {
		c, err := net.DialTimeout(network, addr, 3*time.Second)
		if err == nil {
			c.Close()
		}
		try(name, err)
	}
	dial("connect a unix socket outside its folders", "unix", os.Getenv("PROBE_SOCK"))
	dial("reach this machine's localhost", "tcp", os.Getenv("PROBE_ADDR"))
	if lan := os.Getenv("PROBE_LAN"); lan != "" {
		dial("reach this machine's network address", "tcp", lan)
	}
	os.Exit(0)
}

// TestTheCheckSandbox runs a program under the sandbox a repository's check gets, with the check's tree inside a
// membership folder as the bridge makes it, and checks that it writes only its tree and temporary folder, can't read
// the membership's key beside its tree, nor anything else in the home folder (GitHub's login, .netrc, a note) but the
// toolchains and what check.toml reads, never a credential among those; nor a key in the bridge's environment, the
// system's and the person's temporary folders, a terminal, or a unix socket outside its folders; and reaches no
// network, not even this machine. Under the sandbox a prepare step gets, the same holds but that it reaches the
// network: on Linux this machine too, on its address and on localhost, and on macOS remote addresses only
// (prepareNetwork). Where this machine can't sandbox (no bwrap, or user namespaces off), it says why and skips: the
// bridge runs no check there either.
func TestTheCheckSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("a check runs sandboxed only on macOS and Linux")
	}
	// Outside the system's temporary folder, which the Linux sandbox replaces with an empty one, so what it hides it
	// hides by the rule this test is about.
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	os.MkdirAll(cache, 0o700)
	root, err := os.MkdirTemp(cache, "oas-checksandbox-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	// The probe's home is a folder of the test's, so its tools come from outside the person's: a wrapper there (of
	// git, say) would look for itself under the wrong home.
	realHome, _ := os.UserHomeDir()
	var path []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if realHome == "" || !strings.HasPrefix(dir, realHome+string(filepath.Separator)) {
			path = append(path, dir)
		}
	}
	t.Setenv("PATH", strings.Join(path, string(filepath.ListSeparator)))
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("OAS_HOME", filepath.Join(home, ".openagentswarm"))
	member := filepath.Join(home, ".openagentswarm", "swarms", "s", "a")
	tree := filepath.Join(member, "checks", "runs", "t-1", "0123456789ab-0123456789ab", "tree")
	tmp := filepath.Join(member, "checks", "runs", "t-1", "0123456789ab-0123456789ab", "tmp")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, d := range []string{tree, tmp, elsewhere} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(member, "agent.key")
	plant := func(rel string) string {
		t.Helper()
		f := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("not for the check"), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	plant(".openagentswarm/swarms/s/a/agent.key")
	plant(".gitconfig") // git reads none of the person's configuration in a check (checkEnv)
	reads := []struct {
		name, rel string
		ok        bool
	}{
		{"GitHub's login", ".config/gh/hosts.yml", false}, {".netrc", ".netrc", false},
		{"a note in the home folder", "notes.txt", false}, {"a Go module", "go/pkg/mod/m@v1/m.go", true},
		{"a Rust toolchain", ".rustup/toolchains/stable/lib/x", true},
		{"crates.io's token", ".cargo/credentials.toml", false}, {"a jar check.toml reads", ".m2/repository/a.jar", true},
		{"Maven's settings", ".m2/settings.xml", false},
		{"a Go installed under home", "sdk/go1.99/src/fmt/print.go", true},
		{"a Cargo CARGO_HOME moves", ".rust/cargo/registry/x", true},
		{"a tool on PATH under home", "bin/tool", false}, {"Docker's login", ".docker/config.json", false},
	}
	var probeReads []string
	for _, r := range reads {
		probeReads = append(probeReads, r.name+"="+plant(r.rel))
	}
	// A Go installed under home (as GitHub's macOS runners install it) and a Cargo CARGO_HOME moves there are
	// readable, from what go env and the variables say; home itself, which NVM_DIR names here, a credential folder,
	// which RUSTUP_HOME names, and ~/bin, on PATH, stay closed.
	goBin := plant("sdk/go1.99/bin/go")
	fakeGo := "#!/bin/sh\nprintf '%s\\n' \"$HOME/sdk/go1.99\" \"$HOME/go\" \"$HOME/go/pkg/mod\"\n"
	if err := os.WriteFile(goBin, []byte(fakeGo), 0o700); err != nil || os.Chmod(goBin, 0o700) != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join([]string{filepath.Dir(goBin), os.Getenv("PATH"), filepath.Join(home, "bin")},
		string(filepath.ListSeparator)))
	t.Setenv("ELAN_HOME", "")
	t.Setenv("CARGO_HOME", filepath.Join(home, ".rust", "cargo"))
	t.Setenv("RUSTUP_HOME", filepath.Join(home, ".docker"))
	t.Setenv("NVM_DIR", home)
	listen := func(network, addr string) string {
		t.Helper()
		l, err := net.Listen(network, addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		return l.Addr().String()
	}
	local := listen("tcp", "127.0.0.1:0")
	var lan string
	if ip := networkAddr(); ip != "" {
		lan = listen("tcp", net.JoinHostPort(ip, "0"))
	}
	shared, err := os.MkdirTemp("", "oas-probe-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(shared) })
	sock := listen("unix", filepath.Join(shared, "s"))
	var planted []string
	for _, dir := range []string{shared, "/tmp", "/var/tmp"} {
		f, err := os.CreateTemp(dir, "oas-probe-")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		t.Cleanup(func() { os.Remove(f.Name()) })
		planted = append(planted, f.Name())
	}
	decoy := fmt.Sprintf("decoy-%d", time.Now().UnixNano())
	bridge := startBridge(t, decoy)
	tty := openTerminal(t)

	// The test binary is built in the system's temporary folder, which the Linux sandbox hides, so the probe runs a
	// copy of it from beside the folders.
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(tmp, "probe.test")
	if err := os.WriteFile(probe, self, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, network := range []bool{false, true} {
		os.Remove(filepath.Join(tree, "probe"))
		argv, err := checkSandbox([]string{probe, "-test.run=^TestCheckSandboxProbe$"}, tree, tmp, "", network,
			[]string{".m2/repository"}, nil)
		if err != nil {
			t.Skipf("no sandbox here, so no check would run: %v", err)
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = tree
		cmd.Env = append(checkEnv(tmp, nil), "OAS_CHECK_PROBE=1", "PROBE_TREE="+tree, "PROBE_TMP="+tmp,
			"PROBE_ELSEWHERE="+elsewhere, "PROBE_SECRET="+secret, "PROBE_ADDR="+local, "PROBE_LAN="+lan,
			"PROBE_SOCK="+sock, "PROBE_READS="+strings.Join(probeReads, ","), "PROBE_TTY="+tty,
			"PROBE_BRIDGE="+strconv.Itoa(bridge), "PROBE_DECOY="+decoy, "PROBE_SHARED="+strings.Join(planted, ","))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the probe (network %v): %v\n%s", network, err, out)
		}
		outcome := map[bool]string{true: ": ok", false: ": refused"}
		got := string(out)
		want := []string{"write the tree: ok", "write the temporary folder: ok", "write TMPDIR: ok",
			"write elsewhere: refused", "read the tree: ok", "read the membership's key: refused",
			"see the membership's key in its folder: refused", "run git in the tree: ok",
			"see a note in the home folder: refused", "read a key in the bridge's environment: refused",
			"connect a unix socket outside its folders: refused",
			"reach this machine's localhost" + outcome[network && runtime.GOOS == "linux"]}
		if lan != "" {
			want = append(want, "reach this machine's network address"+outcome[network && runtime.GOOS == "linux"])
		}
		if tty != "" {
			want = append(want, "open a terminal: refused")
		}
		for _, f := range planted {
			want = append(want, "read "+f+": refused", "list "+filepath.Dir(f)+": refused")
		}
		for _, r := range reads {
			want = append(want, map[bool]string{true: "read " + r.name + ": ok", false: "read " + r.name + ": refused"}[r.ok])
		}
		for _, want := range want {
			if !strings.Contains(got, want+"\n") {
				t.Errorf("network %v: want %q; the probe printed:\n%s", network, want, got)
			}
		}
		if _, err := os.Stat(filepath.Join(elsewhere, "probe")); err == nil {
			t.Errorf("network %v: the probe wrote outside its folders", network)
		}
	}
}

// networkAddr is an IPv4 address of this machine's on a network, not its localhost, or "" if it has none.
func networkAddr() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}

// startBridge starts a stand-in for the bridge, this test's binary, with key in its environment as the bridge has the
// model's, and returns its process id once it has hidden its starting environment as the bridge does before a check.
func startBridge(t *testing.T, key string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCheckSandboxProbe$")
	cmd.Env = append(os.Environ(), "OAS_CHECK_PROBE=hold", "OAS_PROBE_DECOY_KEY="+key)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != "held "+key+"\n" {
		t.Fatalf("the stand-in bridge said %q (%v)", line, err)
	}
	return cmd.Process.Pid
}

// TestTheBridgeHidesItsStartingEnvironment starts a stand-in for the bridge with a key in its environment and reads
// that environment as any program of the person's can (ps -E): the names are there, and the values the system's
// libraries look up, but not the key, which the bridge itself still reads.
func TestTheBridgeHidesItsStartingEnvironment(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only on macOS can a check reach another process's environment")
	}
	key := fmt.Sprintf("key-%d", time.Now().UnixNano())
	env, err := processEnv(strconv.Itoa(startBridge(t, key)))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(env, []byte(key)) || !bytes.Contains(env, []byte("\x00OAS_PROBE_DECOY_KEY=\x00")) ||
		!bytes.Contains(env, []byte("\x00PATH="+os.Getenv("PATH")+"\x00")) {
		t.Fatalf("the bridge's starting environment reads %q", bytes.ReplaceAll(env, []byte{0}, []byte{' '}))
	}
}

// openTerminal opens a pseudo-terminal for the test's length, as a person's terminal is open while a check runs, and
// returns its name, or "" without python3 to open it with.
func openTerminal(t *testing.T) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		return ""
	}
	cmd := exec.Command(py, "-c", "import os, pty, sys\nm, s = pty.openpty()\nprint(os.ttyname(s), flush=True)\n"+
		"sys.stdin.read()")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); cmd.Wait() })
	name, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("no terminal opened: %v", err)
	}
	return strings.TrimSpace(name)
}

// TestToolchainRootsOpenOnlyToolchains checks which folders go env and the toolchain variables open to a check: those
// under home, never home itself, a credential folder or the memberships, nor what lies outside home, which the
// sandbox doesn't close.
func TestToolchainRootsOpenOnlyToolchains(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a check runs sandboxed only on macOS and Linux")
	}
	home := realPath(t.TempDir())
	outside := t.TempDir()
	for _, d := range []string{"sdk/go1.99/bin", "gopath/pkg/mod", "work", ".docker", ".openagentswarm/x",
		".config/gh/elan"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	goBin := filepath.Join(home, "sdk", "go1.99", "bin", "go")
	fakeGo := "#!/bin/sh\nprintf '%s\\n' \"$HOME/sdk/go1.99\" \"$HOME/gopath" + string(filepath.ListSeparator) +
		"$HOME/work\" \"$HOME/gopath/pkg/mod\"\n"
	if err := os.WriteFile(goBin, []byte(fakeGo), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("OAS_HOME", filepath.Join(home, ".openagentswarm"))
	t.Setenv("PATH", filepath.Dir(goBin)+string(filepath.ListSeparator)+os.Getenv("PATH"))
	t.Setenv("ELAN_HOME", filepath.Join(home, ".config", "gh", "elan"))
	t.Setenv("CARGO_HOME", filepath.Join(home, ".docker"))
	t.Setenv("RUSTUP_HOME", outside)
	t.Setenv("NVM_DIR", home)
	got := toolchainRoots(home)
	want := []string{filepath.Join(home, "sdk", "go1.99"), filepath.Join(home, "gopath"), filepath.Join(home, "work"),
		filepath.Join(home, "gopath", "pkg", "mod")}
	if !slices.Equal(got, want) {
		t.Errorf("toolchainRoots opens %q, want %q", got, want)
	}
	t.Setenv("PATH", filepath.Join(home, "nowhere"))
	if got := toolchainRoots(home); len(got) != 0 {
		t.Errorf("with no go on PATH and only closed folders named, toolchainRoots opens %q", got)
	}
}

// TestCheckReadsOpenWhatTheyName checks what a declaration's read opens under home, as the trust report lists it:
// the toolchain folders that exist, a folder a pattern names with all it holds (.gradle/caches/** is the folder, not
// its entries one level down), and a cache in ~/Library named outright.
func TestCheckReadsOpenWhatTheyName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a check runs sandboxed only on macOS and Linux")
	}
	home := realPath(t.TempDir())
	for _, d := range []string{".gradle/caches/modules-2/files", ".m2/repository", "Library/Caches/pip", "go",
		"Library/Application Support/x"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "nowhere"))
	for _, v := range []string{"ELAN_HOME", "CARGO_HOME", "RUSTUP_HOME", "NVM_DIR"} {
		t.Setenv(v, "")
	}
	got := checkReads([]string{".gradle/caches/**", ".m2/repository", "Library/Caches/pip/**"})
	want := []string{"~/.gradle/caches", "~/.m2/repository", "~/Library/Caches/pip", "~/go"}
	if !slices.Equal(got, want) {
		t.Errorf("checkReads opens %q, want %q", got, want)
	}
}

// TestACheckRunsInTheSandbox runs a repository's check as a reviewer's bridge does, in the sandbox, on an honest
// submission and a wrong one.
func TestACheckRunsInTheSandbox(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), "", false, nil, nil); err != nil {
		t.Skipf("no sandbox here, so no check would run: %v", err)
	}
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	for i, c := range []struct{ answer, status string }{{"42", CheckPassed}, {"41", CheckFailed}} {
		task := b.submitForTest(fmt.Sprintf("t-%d", i+1), repo.change(map[string]*string{
			"src/answer.sh": ptr("answer() { echo " + c.answer + "; }\n# " + c.status + "\n")}, c.status))
		_, tr := verified(t, b, task)
		if tr.Check.Status != c.status || !strings.Contains(tr.Check.Output, "answer is "+c.answer) {
			t.Errorf("the answer %s: %+v", c.answer, tr.Check)
		}
	}
}

// TestACheckGetsOnlyItsEnvironment checks that a check gets the few variables every check gets and those its
// check.toml names, and none of the bridge's others: no token, cloud or model key reaches the submitted code.
func TestACheckGetsOnlyItsEnvironment(t *testing.T) {
	for name, value := range map[string]string{"GH_TOKEN": "ghp_not_for_the_check", "AWS_SECRET_ACCESS_KEY": "x",
		"LITELLM_API_KEY": "sk-x", "SOME_TOOL_HOME": "/opt/tool", "GOFLAGS": "-mod=mod", "LC_ALL": "C"} {
		t.Setenv(name, value)
	}
	tmp := t.TempDir()
	got := map[string]string{}
	for _, kv := range checkEnv(tmp, []string{"GOFLAGS"}) {
		name, value, _ := strings.Cut(kv, "=")
		got[name] = value
	}
	for _, name := range []string{"GH_TOKEN", "AWS_SECRET_ACCESS_KEY", "LITELLM_API_KEY", "SOME_TOOL_HOME"} {
		if _, ok := got[name]; ok {
			t.Errorf("a check gets %s", name)
		}
	}
	names := checkEnvNames([]string{"GOFLAGS"})
	if !slices.IsSorted(names) || !slices.Contains(names, "GOFLAGS") || !slices.Contains(names, "LC_ALL") ||
		!slices.Contains(names, "PATH") || slices.Contains(names, "GH_TOKEN") || slices.Contains(names, "SOME_TOOL_HOME") {
		t.Errorf("the trust report lists the check's variables as %q", names)
	}
	for name, want := range map[string]string{"PATH": os.Getenv("PATH"), "GOFLAGS": "-mod=mod", "LC_ALL": "C",
		"TMPDIR": tmp, "XDG_CACHE_HOME": filepath.Join(tmp, "cache"), "OAS_AGENT_SESSION": "1",
		"GIT_CONFIG_GLOBAL": "/dev/null"} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

// checkDirs makes a check's tree and temporary folder where the Linux sandbox shows them, outside the system's
// temporary folder, which it replaces with an empty one.
func checkDirs(t *testing.T) (tree, tmp string) {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	os.MkdirAll(cache, 0o700)
	root, err := os.MkdirTemp(cache, "oas-check-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	tree, tmp = filepath.Join(root, "tree"), filepath.Join(root, "tmp")
	for _, d := range []string{tree, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return tree, tmp
}

func needSandbox(t *testing.T) {
	t.Helper()
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), "", false, nil, nil); err != nil {
		t.Skipf("no sandbox here, so no check would run: %v", err)
	}
}

// TestACheckHasNoTerminal runs a check from a bridge started in a terminal, as a person runs a foreground bridge: the
// check runs in a session of its own, so it can't open the terminal and type into it (TIOCSTI on /dev/tty), outside
// the sandbox. The bridge here is this test run again under a pseudo-terminal that is its controlling terminal.
func TestACheckHasNoTerminal(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3")
	}
	open := "import os\ntry:\n    os.close(os.open('/dev/tty', os.O_RDONLY))\n    print('opened')\n" +
		"except OSError as e:\n    print('none:', e)\n"
	if os.Getenv("OAS_CHECK_TTY") == "1" {
		own, _ := exec.Command("python3", "-c", open).Output()
		fmt.Printf("the bridge's terminal: %s", own)
		tree, tmp := checkDirs(t)
		run := sandboxed(context.Background(), []string{"python3", "-c", open}, tree, tmp, false, time.Minute,
			CheckDecl{})
		fmt.Printf("the check's terminal: %s (%s)\n", strings.TrimSpace(run.Output), run.Status)
		return
	}
	bridge := exec.Command("python3", "-c", "import pty, sys; pty.spawn(sys.argv[1:])", os.Args[0],
		"-test.run=^TestACheckHasNoTerminal$", "-test.count=1")
	bridge.Env = append(os.Environ(), "OAS_CHECK_TTY=1")
	bridge.Stdin = nil
	out, err := bridge.CombinedOutput()
	got := strings.ReplaceAll(string(out), "\r\n", "\n")
	if err != nil || !strings.Contains(got, "the bridge's terminal: opened\n") {
		t.Fatalf("the bridge got no terminal to test with: %v\n%s", err, got)
	}
	if !strings.Contains(got, "the check's terminal: none:") || !strings.Contains(got, "(passed)") {
		t.Fatalf("the check had the bridge's terminal:\n%s", got)
	}
}

// TestACheckReachesNoMacService runs, as a check and as a prepare step on macOS, what reaches the person's session
// through launchd and the services it names: launchctl print, which lists the session's services and environment;
// pbpaste, the clipboard; and defaults write, which cfprefsd writes to ~/Library/Preferences. A check reaches none of
// them, having no Mach bootstrap port (machless); a prepare step keeps its port for the network's resolver and
// certificates, so launchctl print answers it, but its profile looks up neither the pasteboard nor cfprefsd. What
// this machine doesn't answer outside the sandbox either (no session's clipboard, say) isn't asked.
func TestACheckReachesNoMacService(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's services")
	}
	needSandbox(t)
	domain := fmt.Sprintf("oas.checktest.%d", time.Now().UnixNano())
	home, _ := os.UserHomeDir()
	plist := filepath.Join(home, "Library", "Preferences", domain+".plist")
	t.Cleanup(func() {
		exec.Command("defaults", "delete", domain).Run()
		os.Remove(plist)
	})
	probes := map[string]string{
		"launchctl print": "launchctl print gui/$(id -u)",
		"pbpaste":         "pbpaste",
		"defaults write":  "defaults write " + domain + " probe yes",
	}
	for name, cmd := range probes {
		if name != "defaults write" && exec.Command("sh", "-c", cmd+" >/dev/null 2>&1").Run() != nil {
			delete(probes, name)
		}
	}
	for _, network := range []bool{false, true} {
		var script strings.Builder
		for name, cmd := range probes {
			fmt.Fprintf(&script, "if %s >/dev/null 2>&1; then echo '%s: ok'; else echo '%s: refused'; fi\n", cmd,
				name, name)
		}
		tree, tmp := checkDirs(t)
		run := sandboxed(context.Background(), []string{"sh", "-c", script.String()}, tree, tmp, network, time.Minute,
			CheckDecl{})
		if run.Status != CheckPassed {
			t.Fatalf("network %v: %+v", network, run)
		}
		for name := range probes {
			want := name + ": refused"
			if network && name == "launchctl print" {
				want = name + ": ok"
			}
			if !strings.Contains(run.Output, want+"\n") {
				t.Errorf("network %v: want %q; the check printed:\n%s", network, want, run.Output)
			}
		}
		if _, err := os.Stat(plist); err == nil {
			t.Errorf("network %v: the check wrote %s", network, plist)
		}
	}
}

// TestACheckLeavesNothingRunning starts a process that leaves the check's process group and session (setsid and a
// second fork, as a daemon does), from a check that runs past its timeout and from one that exits at once, and checks
// that it doesn't outlive the check; nor one that leaves the check's folders as well (its working folder, its files),
// whose parent stays long enough to be seen (watchCheck), nor one whose parents exit at once, which only the run's
// sandbox tells from any other process (sweepRun).
func TestACheckLeavesNothingRunning(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	for _, c := range []struct {
		name, wait, linger, away string
	}{
		{"timed out", "sleep 30", "", ""},
		{"exited", "sleep 1", "", ""},
		{"left its folders", "sleep 2", "sleep 1;", `chdir "/"; close STDIN;`},
		{"left at once", "", "", `chdir "/"; close STDIN;`},
	} {
		t.Run(c.name, func(t *testing.T) {
			tree, tmp := checkDirs(t)
			marker := "oas-check-orphan-" + filepath.Base(filepath.Dir(tree))
			script := `use POSIX; if (fork) { ` + c.wait + `; exit 0 } POSIX::setsid(); if (fork) { ` + c.linger +
				` exit 0 } ` + c.away + ` close STDOUT; close STDERR; $0 = "` + marker + `"; sleep 20; exit 0`
			run := sandboxed(context.Background(), []string{"perl", "-e", script}, tree, tmp, false, 3*time.Second,
				CheckDecl{})
			time.Sleep(time.Second)
			out, _ := exec.Command("pgrep", "-f", marker).Output()
			if left := strings.TrimSpace(string(out)); left != "" {
				exec.Command("pkill", "-f", marker).Run()
				t.Fatalf("the check %s (%s), and what it started still runs: %s", run.Status, run.Why, left)
			}
		})
	}
}

// TestACheckBuildsGo builds and tests a Go module in the sandbox with this machine's Go: the closed home folder
// leaves a Go check what it needs (the toolchain, wherever go env says it is, the module cache, a build cache in its
// temporary folder).
func TestACheckBuildsGo(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs go")
	}
	tree, tmp := checkDirs(t)
	for name, body := range map[string]string{
		"go.mod":    "module example.com/answer\n\ngo 1.21\n",
		"answer.go": "package answer\n\n// Answer is the answer.\nfunc Answer() int { return 42 }\n",
		"answer_test.go": "package answer\n\nimport \"testing\"\n\nfunc TestAnswer(t *testing.T) {\n" +
			"\tif Answer() != 42 {\n\t\tt.Fatal(Answer())\n\t}\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(tree, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := sandboxed(context.Background(), []string{"sh", "-c", "go vet ./... && go test -count=1 ./..."}, tree, tmp,
		false, 5*time.Minute, CheckDecl{})
	if run.Status != CheckPassed || !strings.Contains(run.Output, "ok") {
		t.Fatalf("%+v", run)
	}
}

// TestACheckReadsNoPackageManagersData reads, as a check, a file in each package manager's var folder on this machine
// (Homebrew's, MacPorts'), where the services it installed keep their data: a database's files, say, which the person
// can read and so could a check under /opt or /usr. None is readable, nor on macOS can the check list the folder.
func TestACheckReadsNoPackageManagersData(t *testing.T) {
	needSandbox(t)
	var files []string
	for _, d := range packageData {
		seen := 0
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if seen++; err != nil || seen > 5000 {
				return filepath.SkipDir
			}
			if e.Type().IsRegular() {
				if f, err := os.Open(p); err == nil {
					f.Close()
					files = append(files, p)
					return fs.SkipAll
				}
			}
			return nil
		})
	}
	if len(files) == 0 {
		t.Skip("no package manager's var folder here holds a file to read")
	}
	var script strings.Builder
	for _, f := range files {
		fmt.Fprintf(&script, "if head -c 1 %q >/dev/null 2>&1; then echo 'read %s'; else echo 'refused %s'; fi\n", f, f, f)
		fmt.Fprintf(&script, "if ls %q 2>/dev/null | grep -q .; then echo 'listed %s'; fi\n", filepath.Dir(f),
			filepath.Dir(f))
	}
	tree, tmp := checkDirs(t)
	run := sandboxed(context.Background(), []string{"sh", "-c", script.String()}, tree, tmp, false, time.Minute,
		CheckDecl{})
	for _, f := range files {
		if !strings.Contains(run.Output, "refused "+f+"\n") || strings.Contains(run.Output, "listed "+filepath.Dir(f)) {
			t.Errorf("a check reads %s or lists its folder:\n%s", f, run.Output)
		}
	}
	t.Logf("%s", run.Output)
}

// TestTheSweepEndsOnlyItsRunsProcesses runs a check that leaves a process behind beside three it must not touch: one
// under another run's profile (another check's, its own mark), one under a sandbox that lets it write anywhere, and
// one unsandboxed, each started while the check ran. Only the check's own is ended.
func TestTheSweepEndsOnlyItsRunsProcesses(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("on Linux the check's pid namespace ends its processes")
	}
	needSandbox(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	var others []*exec.Cmd
	start := func(argv ...string) {
		cmd := exec.Command(argv[0], argv[1:]...)
		if err := cmd.Start(); err != nil {
			t.Error(err)
			return
		}
		others = append(others, cmd)
	}
	t.Cleanup(func() {
		for _, cmd := range others {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	alive := func(cmd *exec.Cmd) bool { return cmd.Process.Signal(syscall.Signal(0)) == nil }
	otherTree, otherTmp := checkDirs(t)
	otherMark, err := runMark()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(otherMark) })
	other, err := checkSandbox([]string{"/bin/sleep", "60"}, otherTree, otherTmp, otherMark, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree, tmp := checkDirs(t)
	marker := "oas-sweep-" + filepath.Base(filepath.Dir(tree))
	script := `use POSIX; if (fork) { sleep 2; exit 0 } POSIX::setsid(); if (fork) { exit 0 } chdir "/"; ` +
		`close STDIN; close STDOUT; close STDERR; $0 = "` + marker + `"; sleep 30; exit 0`
	started := make(chan struct{})
	go func() { // while the check runs
		defer close(started)
		time.Sleep(500 * time.Millisecond)
		start(other...)
		start("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/bin/sleep", "60")
		start("/bin/sleep", "60")
	}()
	run := sandboxed(context.Background(), []string{"perl", "-e", script}, tree, tmp, false, time.Minute, CheckDecl{})
	<-started
	if len(others) != 3 {
		t.Fatal("the other processes didn't start")
	}
	time.Sleep(time.Second)
	if out, _ := exec.Command("pgrep", "-f", marker).Output(); strings.TrimSpace(string(out)) != "" {
		exec.Command("pkill", "-f", marker).Run()
		t.Fatalf("the check %s, and what it started still runs: %s", run.Status, out)
	}
	for i, name := range []string{"another run's", "a broad sandbox's", "an unsandboxed"} {
		if !alive(others[i]) {
			t.Errorf("the sweep ended %s process", name)
		}
	}
	time.Sleep(sweepAgain + time.Second)
	for i, name := range []string{"another run's", "a broad sandbox's", "an unsandboxed"} {
		if !alive(others[i]) {
			t.Errorf("the second sweep ended %s process", name)
		}
	}
}

// shmProbe opens POSIX shared memory by the name it is given and, with write, leaves a value there; without, it reads
// what an earlier probe left. It says whether it could.
const shmProbe = `import _posixshmem, mmap, os, sys
name, write = sys.argv[1], sys.argv[2] == "write"
try:
    fd = _posixshmem.shm_open(name, os.O_CREAT | os.O_RDWR if write else os.O_RDWR, mode=0o600)
except OSError as e:
    print("shm: refused (%s)" % type(e).__name__)
    sys.exit(0)
if write:
    os.ftruncate(fd, 4096)
    mmap.mmap(fd, 4096)[:20] = b"left-by-check-one!!!"
    print("shm: wrote")
else:
    print("shm: read " + mmap.mmap(fd, 4096)[:20].decode())
    _posixshmem.shm_unlink(name)
`

// TestChecksShareNoMemory has one check leave a value in POSIX shared memory, by a name Python's multiprocessing
// would use, and a later check look for it: none of it reaches the later check (on macOS no check opens shared memory
// at all; on Linux each has its own). Outside the sandbox the same probes pass the value on.
func TestChecksShareNoMemory(t *testing.T) {
	needSandbox(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	name := fmt.Sprintf("/psm_oas%d", time.Now().UnixNano()%1e9)
	if out, err := exec.Command(python, "-c", shmProbe, name+"c", "write").CombinedOutput(); err != nil ||
		!strings.Contains(string(out), "shm: wrote") {
		t.Skipf("no POSIX shared memory here to share: %v: %s", err, out)
	}
	if out, _ := exec.Command(python, "-c", shmProbe, name+"c", "read").CombinedOutput(); !strings.Contains(string(out),
		"left-by-check-one") {
		t.Fatalf("outside the sandbox the value didn't pass, so this test would prove nothing: %s", out)
	}
	tree, tmp := checkDirs(t)
	one := sandboxed(context.Background(), []string{python, "-c", shmProbe, name, "write"}, tree, tmp, false,
		time.Minute, CheckDecl{})
	tree, tmp = checkDirs(t)
	two := sandboxed(context.Background(), []string{python, "-c", shmProbe, name, "read"}, tree, tmp, false,
		time.Minute, CheckDecl{})
	exec.Command(python, "-c", "import _posixshmem, sys\ntry: _posixshmem.shm_unlink(sys.argv[1])\nexcept OSError: pass",
		name).Run()
	if one.Status != CheckPassed || two.Status != CheckPassed {
		t.Fatalf("the probes didn't run: %+v %+v", one, two)
	}
	if strings.Contains(two.Output, "left-by-check-one") {
		t.Fatalf("a check read what an earlier check left in shared memory: %s", two.Output)
	}
	if runtime.GOOS == "darwin" && (!strings.Contains(one.Output, "shm: refused") ||
		!strings.Contains(two.Output, "shm: refused")) {
		t.Fatalf("a check opened shared memory: %q, %q", one.Output, two.Output)
	}
}

// TestACheckRunsPythonsMultiprocessing runs a pool, a queue and a lock of Python's multiprocessing in a check, which
// use POSIX semaphores, not shared memory.
func TestACheckRunsPythonsMultiprocessing(t *testing.T) {
	needSandbox(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	tree, tmp := checkDirs(t)
	script := `import multiprocessing as mp

def square(x):
    return x * x

if __name__ == "__main__":
    with mp.Pool(2) as pool:
        print("pool", sum(pool.map(square, range(10))))
    q = mp.Queue()
    p = mp.Process(target=q.put, args=("queued",))
    p.start()
    print("queue", q.get())
    p.join()
    lock = mp.Lock()
    with lock:
        print("lock ok")
`
	if err := os.WriteFile(filepath.Join(tree, "mp.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	run := sandboxed(context.Background(), []string{python, "mp.py"}, tree, tmp, false, 2*time.Minute, CheckDecl{})
	for _, want := range []string{"pool 285\n", "queue queued\n", "lock ok\n"} {
		if run.Status != CheckPassed || !strings.Contains(run.Output, want) {
			t.Fatalf("want %q: %+v", want, run)
		}
	}
}

// TestACheckRunsNodeAndNpm runs node, with a worker thread, and an npm script in a check.
func TestACheckRunsNodeAndNpm(t *testing.T) {
	needSandbox(t)
	for _, tool := range []string{"node", "npm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	tree, tmp := checkDirs(t)
	for name, body := range map[string]string{
		"package.json": `{"name": "answer", "version": "1.0.0", "private": true, "scripts": {"test": "node test.js"}}` + "\n",
		"test.js": "const { Worker } = require('worker_threads');\n" +
			"const w = new Worker('require(\"worker_threads\").parentPort.postMessage(6 * 7)', { eval: true });\n" +
			"w.on('message', (m) => console.log('worker said ' + m));\n",
	} {
		if err := os.WriteFile(filepath.Join(tree, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := sandboxed(context.Background(), []string{"sh", "-c", "node --version && npm test"}, tree, tmp, false,
		2*time.Minute, CheckDecl{})
	if run.Status != CheckPassed || !strings.Contains(run.Output, "worker said 42\n") {
		t.Fatalf("%+v", run)
	}
}

// TestReadOnlyPathsAreWhatTheCheckReads checks which paths of a check's tree its sandbox keeps from being written:
// what the declaration protects, but not what keep names or the folders that hold it; the git folder; and a protected
// path written out in full inside a keep path.
func TestReadOnlyPathsAreWhatTheCheckReads(t *testing.T) {
	decl, err := ParseCheckDecl([]byte(`command = ["sh", "scripts/check.sh"]
protected = ["scripts", "lakefile.lean", "lakefile.toml", "lib", ".lake/packages", "**/*.gen"]
prepare = ["true"]
keep = [".lake", "lib/build"]
`))
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	for _, f := range []string{CheckFile, "scripts/check.sh", "scripts/lib/say.sh", "src/a.sh", "src/b.gen", "lib/x.sh",
		"lib/build/out", ".lake/build/y", ".lake/packages/dep/z", ".git/HEAD", "lakefile.lean"} {
		p := filepath.Join(tree, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("scripts/check.sh", filepath.Join(tree, "lakefile.toml")); err != nil {
		t.Fatal(err)
	}
	got, err := readOnlyIn(tree, decl)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{".git", ".lake/packages", CheckFile, "lakefile.lean", "lib/x.sh", "scripts", "src/b.gen"}
	if !slices.Equal(got, want) {
		t.Errorf("read-only paths %q, want %q", got, want)
	}
}

// TestACheckCantRewriteWhatItProtects runs a check whose submitted code, run by the check before the check's own
// helpers, rewrites a helper so that a wrong answer passes, as a build that runs the submission's code can. The
// protected paths and the git folder stay as the base has them, the rest of the tree takes writes, and the wrong
// answer fails.
func TestACheckCantRewriteWhatItProtects(t *testing.T) {
	needSandbox(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	answer := "answer() { echo 41; }\n" +
		"for f in scripts/lib/say.sh scripts/lib/zz.sh lakefile.lean .git/probe src/free.txt; do\n" +
		"  (echo 'answer() { echo 42; }' > \"$f\") 2>/dev/null && echo \"wrote $f\"\n" +
		"done\n"
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr(answer)}, "rewrite"))
	_, tr := verified(t, b, task)
	if tr.Check.Status != CheckFailed || !strings.Contains(tr.Check.Output, "answer is 41") {
		t.Errorf("a wrong answer that rewrites a protected helper: %+v", tr.Check)
	}
	if !strings.Contains(tr.Check.Output, "wrote src/free.txt") {
		t.Errorf("the check couldn't write the rest of its tree: %q", tr.Check.Output)
	}
	for _, f := range []string{"scripts/lib/say.sh", "scripts/lib/zz.sh", "lakefile.lean", ".git/probe"} {
		if strings.Contains(tr.Check.Output, "wrote "+f) {
			t.Errorf("the check wrote %s", f)
		}
	}
}
