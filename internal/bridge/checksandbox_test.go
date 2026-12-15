package bridge

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestCheckSandboxProbe is the program TestTheCheckSandbox runs in the sandbox: it tries what a check may and may
// not do and prints how each went. Run on its own, it does nothing.
func TestCheckSandboxProbe(t *testing.T) {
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
	c, err := net.DialTimeout("tcp", os.Getenv("PROBE_ADDR"), 3*time.Second)
	if err == nil {
		c.Close()
	}
	try("reach the network", err)
	os.Exit(0)
}

// TestTheCheckSandbox runs a program under the sandbox a repository's check gets, with the check's tree inside a
// membership folder as the bridge makes it, and checks that it writes only its tree and temporary folder, can't read
// the membership's key beside its tree, nor anything else in the home folder (GitHub's login, .netrc, a note) but the
// toolchains and what check.toml reads, never a credential among those, and reaches no network, not even this
// machine; and under the sandbox a prepare step gets, the same but that it reaches the network. Where this machine can't sandbox (no bwrap, or user
// namespaces off), it says why and skips: the bridge runs no check there either.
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
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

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
		argv, err := checkSandbox([]string{probe, "-test.run=^TestCheckSandboxProbe$"}, tree, tmp, network,
			[]string{".m2/repository"})
		if err != nil {
			t.Skipf("no sandbox here, so no check would run: %v", err)
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = tree
		cmd.Env = append(checkEnv(tmp, nil), "OAS_CHECK_PROBE=1", "PROBE_TREE="+tree, "PROBE_TMP="+tmp,
			"PROBE_ELSEWHERE="+elsewhere, "PROBE_SECRET="+secret, "PROBE_ADDR="+l.Addr().String(),
			"PROBE_READS="+strings.Join(probeReads, ","))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the probe (network %v): %v\n%s", network, err, out)
		}
		reach := "reach the network: refused"
		if network {
			reach = "reach the network: ok"
		}
		got := string(out)
		want := []string{"write the tree: ok", "write the temporary folder: ok", "write TMPDIR: ok",
			"write elsewhere: refused", "read the tree: ok", "read the membership's key: refused",
			"see the membership's key in its folder: refused", "run git in the tree: ok", reach,
			"see a note in the home folder: refused"}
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

// TestACheckRunsInTheSandbox runs a repository's check as a reviewer's bridge does, in the sandbox, on an honest
// submission and a wrong one.
func TestACheckRunsInTheSandbox(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), false, nil); err != nil {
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
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), false, nil); err != nil {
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

// TestACheckLeavesNothingRunning starts a process that leaves the check's process group and session (setsid and a
// second fork, as a daemon does), from a check that runs past its timeout and from one that exits at once, and checks
// that it doesn't outlive the check.
func TestACheckLeavesNothingRunning(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	for _, c := range []struct {
		name string
		wait string
	}{{"timed out", "sleep 30"}, {"exited", "sleep 1"}} {
		t.Run(c.name, func(t *testing.T) {
			tree, tmp := checkDirs(t)
			marker := "oas-check-orphan-" + filepath.Base(filepath.Dir(tree))
			script := `use POSIX; if (fork) { ` + c.wait + `; exit 0 } POSIX::setsid(); if (fork) { exit 0 } ` +
				`close STDOUT; close STDERR; $0 = "` + marker + `"; sleep 20; exit 0`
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
