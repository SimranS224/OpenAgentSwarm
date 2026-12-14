package bridge

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
// the membership's key beside its tree, and reaches no network, not even this machine; and under the sandbox a
// prepare step gets, the same but that it reaches the network. Where this machine can't sandbox (no bwrap, or user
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
	home := filepath.Join(root, "oas-home")
	t.Setenv("OAS_HOME", home)
	member := filepath.Join(home, "swarms", "s", "a")
	tree := filepath.Join(member, "checks", "runs", "t-1", "0123456789ab-0123456789ab", "tree")
	tmp := filepath.Join(member, "checks", "runs", "t-1", "0123456789ab-0123456789ab", "tmp")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, d := range []string{tree, tmp, elsewhere} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(member, "agent.key")
	if err := os.WriteFile(secret, []byte("not for the check"), 0o600); err != nil {
		t.Fatal(err)
	}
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
	probe := filepath.Join(root, "probe.test")
	if err := os.WriteFile(probe, self, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, network := range []bool{false, true} {
		os.Remove(filepath.Join(tree, "probe"))
		argv, err := checkSandbox([]string{probe, "-test.run=^TestCheckSandboxProbe$"}, tree, tmp, network)
		if err != nil {
			t.Skipf("no sandbox here, so no check would run: %v", err)
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = tree
		cmd.Env = append(checkEnv(tmp), "OAS_CHECK_PROBE=1", "PROBE_TREE="+tree, "PROBE_TMP="+tmp,
			"PROBE_ELSEWHERE="+elsewhere, "PROBE_SECRET="+secret, "PROBE_ADDR="+l.Addr().String())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the probe (network %v): %v\n%s", network, err, out)
		}
		reach := "reach the network: refused"
		if network {
			reach = "reach the network: ok"
		}
		got := string(out)
		for _, want := range []string{"write the tree: ok", "write the temporary folder: ok", "write TMPDIR: ok",
			"write elsewhere: refused", "read the tree: ok", "read the membership's key: refused",
			"see the membership's key in its folder: refused", "run git in the tree: ok", reach} {
			if !strings.Contains(got, want+"\n") {
				t.Errorf("network %v: want %q; the probe printed:\n%s", network, want, got)
			}
		}
		if _, err := os.Stat(filepath.Join(elsewhere, "probe")); err == nil {
			t.Errorf("network %v: the probe wrote outside its folders", network)
		}
	}
}

// TestACheckRunsInTheSandbox runs a repository's check as a reviewer's bridge does, in the sandbox, on an honest
// submission and a wrong one.
func TestACheckRunsInTheSandbox(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), false); err != nil {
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
