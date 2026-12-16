package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestEnvScanProbe is the program TestNoChildOfTheBridgeShowsACheckItsSecrets runs as a check: for 8 seconds it reads
// the starting environment of every process it can (ps -E), hashes each value and prints which of the hashes it was
// given it found, never a value. With OAS_ENV_HOLD it instead holds its environment for that many seconds, as a
// program the bridge starts (git, a harness) does. Run on its own, it does nothing.
func TestEnvScanProbe(t *testing.T) {
	if hold := os.Getenv("OAS_ENV_HOLD"); hold != "" {
		d, _ := time.ParseDuration(hold)
		time.Sleep(d)
		os.Exit(0)
	}
	if os.Getenv("OAS_ENV_SCAN") == "" {
		return
	}
	want := map[string]string{}
	for _, h := range strings.Split(os.Getenv("OAS_ENV_SCAN"), ",") {
		label, sum, _ := strings.Cut(h, "=")
		want[sum] = label
	}
	found := map[string]bool{}
	read := func(pid int) {
		env, err := processEnv(strconv.Itoa(pid))
		if err != nil {
			return
		}
		for _, f := range bytes.Split(env, []byte{0}) {
			_, value, ok := bytes.Cut(f, []byte("="))
			if !ok || len(value) == 0 {
				continue
			}
			sum := sha256.Sum256(value)
			if label, ok := want[hex.EncodeToString(sum[:])]; ok && !found[label] {
				found[label] = true
				fmt.Printf("found %s\n", label)
			}
		}
	}
	// Every process once, then those that start after it, over and over: a git lives for milliseconds.
	me := os.Getpid()
	for pid := 1; pid < 100000; pid++ {
		if pid != me {
			read(pid)
		}
	}
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); {
		for pid := me + 1; pid < me+3000; pid++ {
			read(pid)
		}
	}
	fmt.Println("scanned")
	os.Exit(0)
}

// TestNoChildOfTheBridgeShowsACheckItsSecrets runs a check that reads every process's starting environment (as any
// program of the person's can on macOS, Seatbelt or not) while the bridge starts git, Homebrew's where it's installed
// (not hardened, so its environment is readable), and a harness with the model proxy, over and over: neither carries
// the bridge's model key, a forge's token or any other secret of its environment. A control process started with a
// secret of its own shows that the check does read what's there.
func TestNoChildOfTheBridgeShowsACheckItsSecrets(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only on macOS can a check reach another process's environment")
	}
	needSandbox(t)
	if _, err := os.Stat("/opt/homebrew/bin/git"); err == nil {
		t.Setenv("PATH", "/opt/homebrew/bin:"+os.Getenv("PATH"))
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	secrets := map[string]string{"LITELLM_API_KEY": "sk-model-" + stamp, "LITELLM_BASE_URL": "https://models-" +
		stamp + ".invalid", "GH_TOKEN": "ghp_" + stamp, "ANTHROPIC_API_KEY": "sk-ant-" + stamp,
		"STRIPE_SECRET": "sk_live_" + stamp, "SOME_SERVICE_PASSWORD": "pw-" + stamp}
	for name, value := range secrets {
		t.Setenv(name, value)
	}
	control := "control-" + stamp
	var hashes []string
	hash := func(label, value string) {
		sum := sha256.Sum256([]byte(value))
		hashes = append(hashes, label+"="+hex.EncodeToString(sum[:]))
	}
	for name, value := range secrets {
		hash(name, value)
	}
	hash("the control", control)
	tree, tmp := checkDirs(t)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(tmp, "probe.test")
	if err := os.WriteFile(probe, self, 0o700); err != nil {
		t.Fatal(err)
	}
	held := exec.Command(probe, "-test.run=^TestEnvScanProbe$")
	held.Env = []string{"PATH=/usr/bin:/bin", "OAS_ENV_HOLD=30s", "A_KEY_OF_ITS_OWN=" + control}
	if err := held.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Process.Kill(); held.Wait() })

	b := &Bridge{cfg: Config{Agent: "a"}}
	repo := t.TempDir()
	if _, err := b.git(context.Background(), repo, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	proxy := &modelProxy{URL: "http://127.0.0.1:1", Token: "oas-" + stamp}
	stop, done := make(chan struct{}), make(chan struct{})
	var started atomic.Int32
	go func() { // the bridge's other work while a check runs: fetches, mirrors, reviews, headless turns
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			b.git(context.Background(), repo, "status", "--porcelain")
			harness := exec.Command(probe, "-test.run=^TestEnvScanProbe$")
			harness.Env = append(harnessEnv(proxy), "OAS_ENV_HOLD=300ms")
			if harness.Run() == nil {
				started.Add(1)
			}
		}
	}()
	t.Setenv("OAS_ENV_SCAN", strings.Join(hashes, ","))
	run := sandboxed(context.Background(), []string{probe, "-test.run=^TestEnvScanProbe$"}, tree, tmp, false,
		time.Minute, CheckDecl{Env: []string{"OAS_ENV_SCAN"}})
	close(stop)
	<-done
	if run.Status != CheckPassed || !strings.Contains(run.Output, "scanned\n") {
		t.Fatalf("the scan didn't finish: %+v", run)
	}
	if !strings.Contains(run.Output, "found the control\n") {
		t.Fatalf("the check read no process's environment, not even the control's, so it proves nothing:\n%s",
			run.Output)
	}
	if started.Load() == 0 {
		t.Fatal("the bridge started nothing while the check ran")
	}
	for name := range secrets {
		if strings.Contains(run.Output, "found "+name+"\n") {
			t.Errorf("a check read the bridge's %s from a program the bridge started", name)
		}
	}
	t.Logf("%d harnesses and as many gits ran beside the check:\n%s", started.Load(), run.Output)
}

// TestHideEnvironmentKeepsTheSecretsInMemory runs HideEnvironment in a process of its own: the process's environment
// keeps only what the bridge and what it starts look up, and the bridge still reads the rest.
func TestHideEnvironmentKeepsTheSecretsInMemory(t *testing.T) {
	if os.Getenv("OAS_HIDE_ENV") == "1" {
		HideEnvironment()
		for _, name := range []string{"LITELLM_API_KEY", "GH_TOKEN", "OAS_HIDE_ENV", "PATH", "HTTPS_PROXY", "OAS_HOME"} {
			_, inProcess := os.LookupEnv(name)
			fmt.Printf("%s: process %v, bridge %q\n", name, inProcess, getenv(name))
		}
		fmt.Printf("child: %q\n", childEnv(nil))
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHideEnvironmentKeepsTheSecretsInMemory$")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nowhere", "OAS_HIDE_ENV=1", "LITELLM_API_KEY=sk-x", "GH_TOKEN=ghp_x",
		"HTTPS_PROXY=http://proxy.invalid:8080", "OAS_HOME=/oas", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		`LITELLM_API_KEY: process false, bridge "sk-x"`,
		`GH_TOKEN: process false, bridge "ghp_x"`,
		`PATH: process true, bridge "/usr/bin:/bin"`,
		`HTTPS_PROXY: process true, bridge "http://proxy.invalid:8080"`,
		`OAS_HOME: process true, bridge "/oas"`,
		`child: ["PATH=/usr/bin:/bin" "HOME=/nowhere" "LC_ALL=C"]`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("want %q; got:\n%s", want, got)
		}
	}
}

// TestEachChildGetsOnlyWhatItNeeds checks the environments the bridge starts programs with: git gets only the plain
// variables, a harness the toolchains', the network's and its folders too, and the model's sign-in variables only
// when there's no model proxy to give it; none gets a forge's token or anything else of the person's.
func TestEachChildGetsOnlyWhatItNeeds(t *testing.T) {
	for name, value := range map[string]string{"GH_TOKEN": "ghp_x", "LITELLM_API_KEY": "sk-x", "LITELLM_BASE_URL": "https://m",
		"ANTHROPIC_API_KEY": "sk-a", "AWS_SECRET_ACCESS_KEY": "aws", "STRIPE_SECRET": "sk_live", "GOPATH": "/go",
		"HTTPS_PROXY": "http://p:1", "CLAUDE_CONFIG_DIR": "/c", "OAS_HOME": "/oas", "OAS_PERSON": "1", "LC_ALL": "C"} {
		t.Setenv(name, value)
	}
	names := func(env []string) []string {
		var out []string
		for _, kv := range env {
			name, _, _ := strings.Cut(kv, "=")
			out = append(out, name)
		}
		return out
	}
	has := func(env []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.Contains(names(env), w) {
				t.Errorf("lacks %s: %q", w, names(env))
			}
		}
	}
	lacks := func(env []string, unwanted ...string) {
		t.Helper()
		for _, u := range unwanted {
			if slices.Contains(names(env), u) {
				t.Errorf("has %s: %q", u, names(env))
			}
		}
	}
	git := childEnv(nil, "GIT_TERMINAL_PROMPT=0")
	has(git, "PATH", "HOME", "LC_ALL", "GIT_TERMINAL_PROMPT")
	lacks(git, "GH_TOKEN", "LITELLM_API_KEY", "ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY", "STRIPE_SECRET",
		"GOPATH", "HTTPS_PROXY", "CLAUDE_CONFIG_DIR", "OAS_HOME")
	proxied := harnessEnv(&modelProxy{URL: "http://127.0.0.1:1", Token: "oas-t"})
	has(proxied, "PATH", "GOPATH", "HTTPS_PROXY", "CLAUDE_CONFIG_DIR", "OAS_HOME", "OAS_AGENT_SESSION",
		"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "OAS_MODEL_TOKEN")
	lacks(proxied, "GH_TOKEN", "LITELLM_API_KEY", "LITELLM_BASE_URL", "ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY",
		"STRIPE_SECRET", "OAS_PERSON")
	signsIn := harnessEnv(nil)
	has(signsIn, "PATH", "ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY", "OAS_AGENT_SESSION")
	lacks(signsIn, "GH_TOKEN", "STRIPE_SECRET", "OAS_PERSON", "OAS_MODEL_TOKEN")
}
