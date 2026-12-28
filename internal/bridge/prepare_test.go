package bridge

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// The repository the prepare tests review changes to: its prepare step records each run in .lake, which it keeps,
// and says whether it found the untracked file it left the last time; its check prints that record and whether a
// file a submission might plant in .lake is there.
var preparedRepo = map[string]string{
	CheckFile: `command = ["sh", "scripts/check.sh"]
timeout = "1m"
protected = ["scripts"]
prepare = ["sh", "scripts/prepare.sh"]
keep = [".lake"]
`,
	"scripts/prepare.sh": `mkdir -p .lake
if [ -e junk ]; then echo "prepared on a dirty tree" >> .lake/log; else echo "prepared on a clean tree" >> .lake/log; fi
touch junk
`,
	"scripts/check.sh": `cat .lake/log
if [ -e .lake/planted ]; then echo "planted: yes"; else echo "planted: no"; fi
. ./src/answer.sh
[ "$(answer)" = 42 ]
`,
	"src/answer.sh": "answer() { echo 42; }\n",
}

// advance accepts a step on the repository and has b's swarm log it, as the head a submission builds on next.
func (c *codeRepo) advance(b *Bridge, files map[string]string) {
	step := c.step(files, "another step")
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.st.Repos["lib"]
	r.Steps = append(r.Steps, step)
	r.Head = step.Head
}

// TestAPrepareStepRunsOncePerBase checks that the prepare step runs once on each base, however many submissions build
// on it; that what keep names stays from one base to the next while everything else untracked is cleaned away; that
// each check starts with what prepare made; and that a submission can't plant files where keep points, nor change
// the step, both of which are protected changes.
func TestAPrepareStepRunsOncePerBase(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	b := repo.reviewer()
	check := func(id string, edits map[string]*string, log string, planted string, protected string) *TrustReport {
		t.Helper()
		task := b.submitForTest(id, repo.change(edits, id))
		rev, tr := verified(t, b, task)
		var prot []string
		for _, p := range tr.Protected {
			prot = append(prot, p.File+":"+p.Change)
		}
		if tr.Check.Status != CheckPassed || !strings.HasPrefix(tr.Check.Output, log+"planted: "+planted+"\n") ||
			strings.Join(prot, ",") != protected {
			t.Fatalf("%s: protected %q, check %+v; want a pass printing %q, planted %s, protected %q", id, prot,
				tr.Check, log, planted, protected)
		}
		if tr.Prepare != "sh scripts/prepare.sh" || tr.PrepareTimeout != "6h0m0s" || tr.PrepareNetwork != prepareNetwork(false) ||
			!slices.Contains(tr.Env, "PATH") {
			t.Fatalf("%s: the report's prepare step %q, %q, network %q, variables %q", id, tr.Prepare,
				tr.PrepareTimeout, tr.PrepareNetwork, tr.Env)
		}
		err := b.trustRefusal(context.Background(), task, rev, false)
		if (err == nil) != (protected == "") {
			t.Fatalf("%s: refusal %v", id, err)
		}
		return tr
	}
	once := "prepared on a clean tree\n"
	check("t-1", map[string]*string{"src/answer.sh": ptr("answer() { echo $((6 * 7)); }\n")}, once, "no", "")
	check("t-2", map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } # again\n")}, once, "no", "")
	check("t-3", map[string]*string{".lake/planted": ptr("a build of its own\n")}, once, "no", ".lake/planted:added")
	check("t-4", map[string]*string{CheckFile: ptr(strings.Replace(preparedRepo[CheckFile], "scripts/prepare.sh",
		"src/answer.sh", 1))}, once, "no", CheckFile+":modified")

	repo.advance(b, map[string]string{"src/notes.txt": "a new base\n"})
	check("t-5", map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } # on the new base\n")}, once+once,
		"no", "")
	if _, err := os.Stat(filepath.Join(b.Dir, "checks", "prepared", "lib", "tree", ".git")); err == nil {
		t.Fatal("the prepared tree's git folder is in the tree")
	}
}

// reset drops the repository's steps after the first keep, as a voted repo.reset does, and has b's swarm log it.
func (c *codeRepo) reset(b *Bridge, keep int) {
	c.steps = c.steps[:keep]
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.st.Repos["lib"]
	r.Steps = append([]state.RepoStep{}, c.steps...)
	r.Head = c.steps[keep-1].Head
}

// TestAKeptBuildDoesntOutliveAReset checks that what keep holds carries forward only along main's history: once main
// is reset past the base prepare last ran on, the next base's prepared tree starts afresh, so a file an undone step's
// prepare left where keep points (planted here) is gone, and the step runs again from a clean tree.
func TestAKeptBuildDoesntOutliveAReset(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	b := repo.reviewer()
	check := func(id, log, planted string) {
		t.Helper()
		_, tr := verified(t, b, b.submitForTest(id, repo.change(map[string]*string{
			"src/answer.sh": ptr("answer() { echo 42; } # " + id + "\n")}, id)))
		if want := log + "planted: " + planted + "\n"; tr.Check.Status != CheckPassed ||
			!strings.HasPrefix(tr.Check.Output, want) {
			t.Fatalf("%s: check %+v; want a pass printing %q", id, tr.Check, want)
		}
	}
	once := "prepared on a clean tree\n"
	repo.advance(b, map[string]string{"src/notes.txt": "a step main will undo\n"})
	check("t-1", once, "no")
	lake := filepath.Join(b.Dir, "checks", "prepared", "lib", "tree", ".lake")
	if err := os.WriteFile(filepath.Join(lake, "planted"), []byte("a build of the undone step's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo.advance(b, map[string]string{"src/notes.txt": "a step on it\n"})
	check("t-2", once+once, "yes")

	repo.reset(b, 1)
	repo.advance(b, map[string]string{"src/notes.txt": "a step in its place\n"})
	check("t-3", once, "no")
	repo.advance(b, map[string]string{"src/notes.txt": "a step on that\n"})
	check("t-4", once+once, "no")
}

// TestAPrepareThatFailsRefusesTheAccept checks that a prepare step that fails or runs past its timeout leaves the
// check unrun, says why in the report with the step's output, and refuses the accept, and that an accept while the
// step runs is told to come back.
func TestAPrepareThatFailsRefusesTheAccept(t *testing.T) {
	noSandbox(t)
	saved := checkWait
	checkWait = 100 * time.Millisecond
	t.Cleanup(func() { checkWait = saved })
	for _, c := range []struct{ name, prepare, why, output string }{
		{"fails", `prepare = ["sh", "-c", "echo the mirror is down; exit 3"]`,
			"the repository's prepare step, as the base declares it, failed on the base (exit 3", "the mirror is down"},
		{"runs too long", "prepare = [\"sleep\", \"30\"]\nprepare_timeout = \"2s\"",
			"the repository's prepare step ran past its timeout (2s)", ""},
	} {
		files := map[string]string{}
		for k, v := range preparedRepo {
			files[k] = v
		}
		files[CheckFile] = strings.Replace(files[CheckFile], `prepare = ["sh", "scripts/prepare.sh"]`, c.prepare, 1)
		repo := newCodeRepo(t, files)
		b := repo.reviewer()
		task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n#\n")},
			c.name))
		ctx := context.Background()
		rev, err := b.VerifyCode(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		if c.output == "" {
			for deadline := time.Now().Add(time.Minute); b.TrustOf(task).Check.Status != CheckPreparing; {
				if time.Now().After(deadline) {
					t.Fatalf("%s: the step didn't start: %+v", c.name, b.TrustOf(task).Check)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err := b.trustRefusal(ctx, task, rev, false); err == nil ||
				!strings.Contains(err.Error(), "still preparing the commit it builds on") {
				t.Fatalf("%s: an accept while the step runs: %v", c.name, err)
			}
		}
		tr := b.waitCheck(ctx, task, time.Minute)
		if tr.Check.Status != CheckNotRun || !strings.Contains(tr.Check.Why, c.why) ||
			!strings.Contains(tr.Check.Output, c.output) || tr.Check.Exit != nil {
			t.Fatalf("%s: check %+v", c.name, tr.Check)
		}
		err = b.trustRefusal(ctx, task, rev, false)
		if err == nil || !strings.Contains(err.Error(), c.why) || strings.Contains(err.Error(), "mirror is down") {
			t.Fatalf("%s: refusal %v", c.name, err)
		}
	}
}

// TestAPrepareStepHasTheNetworkAndTheCheckDoesnt runs a prepare step and a check in the sandbox: the step reaches a
// server on this machine and keeps what it said, and the check reads that but can't reach the server itself. On macOS,
// where a prepare step reaches remote addresses only, the step's connection to one is let through (it times out or
// finds no route) and the check's is refused.
func TestAPrepareStepHasTheNetworkAndTheCheckDoesnt(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), "", false, nil, nil); err != nil {
		t.Skipf("no sandbox here, so no check would run: %v", err)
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
			fmt.Fprintln(c, "hello from the network")
			c.Close()
		}
	}()
	dial := `exec 3<>/dev/tcp/127.0.0.1/` + fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	fetch, reach, said := dial+"\nhead -n 1 <&3 > .lake/marker\n", "("+dial+") 2>/dev/null", "hello from the network"
	if runtime.GOOS == "darwin" {
		try := `perl -MIO::Socket::INET -e 'IO::Socket::INET->new(PeerAddr => "192.0.2.1:9", Timeout => 2) or print "$!"'`
		fetch = "echo \"the remote address: $(" + try + ")\" > .lake/marker\n"
		reach, said = "! "+try+" | grep -q 'not permitted'", "the remote address: "
	}
	repo := newCodeRepo(t, map[string]string{
		CheckFile: `command = ["bash", "scripts/check.sh"]
timeout = "1m"
prepare = ["bash", "scripts/prepare.sh"]
keep = [".lake"]
`,
		"scripts/prepare.sh": "mkdir -p .lake\n" + fetch,
		"scripts/check.sh": "cat .lake/marker\nif " + reach + "; then echo \"the check reached the " +
			"network\"; exit 1; fi\necho \"the check has no network\"\n",
		"src/answer.sh": "answer() { echo 42; }\n",
	})
	b := repo.reviewer()
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } #\n")},
		"honest"))
	_, tr := verified(t, b, task)
	if tr.Check.Status != CheckPassed || !strings.Contains(tr.Check.Output, said) ||
		strings.Contains(tr.Check.Output, "not permitted") ||
		!strings.Contains(tr.Check.Output, "the check has no network") {
		t.Fatalf("check %+v", tr.Check)
	}
}

// TestSeedKeptFollowsNoLink plants links on the way to a path keep names (packages/*/dist): in the check's tree, a
// folder above it that a submission made a link to a folder of the person's, and in the prepared tree, one that the
// prepare step made a link out. The bridge, which seeds the check's tree unsandboxed, refuses the first and skips the
// second: it neither deletes nor writes the person's files, nor copies them into the tree a check reads.
func TestSeedKeptFollowsNoLink(t *testing.T) {
	decl := CheckDecl{Keep: []string{"packages/*/dist"}}
	prepared, check, victim := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(prepared, "packages", "app", "dist", "bundle.js"), "built")
	write(filepath.Join(victim, "dist", "the-persons-file"), "mine")
	os.MkdirAll(filepath.Join(check, "packages"), 0o700)
	if err := os.Symlink(victim, filepath.Join(check, "packages", "app")); err != nil {
		t.Fatal(err)
	}
	err := seedKept(context.Background(), prepared, check, decl)
	if err == nil || !strings.Contains(err.Error(), "link at packages/app") {
		t.Errorf("seedKept through a link the submission planted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(victim, "dist", "the-persons-file")); err != nil {
		t.Errorf("seedKept deleted a file outside the check's tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(victim, "dist", "bundle.js")); err == nil {
		t.Error("seedKept wrote outside the check's tree")
	}

	// A link in the prepared tree, above what keep names, is passed over; a real folder beside it is copied.
	prepared, check = t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(prepared, "packages"), 0o700)
	if err := os.Symlink(victim, filepath.Join(prepared, "packages", "out")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(prepared, "packages", "app", "dist", "bundle.js"), "built")
	if err := seedKept(context.Background(), prepared, check, decl); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(check, "packages", "out")); err == nil {
		t.Error("seedKept followed a link in the prepared tree")
	}
	if got, err := os.ReadFile(filepath.Join(check, "packages", "app", "dist", "bundle.js")); string(got) != "built" {
		t.Errorf("the kept build: %q %v", got, err)
	}
}

// TestAPrepareStepWithItsNetworkOff runs a prepare step on a membership whose prepare_network is off: it runs as the
// check does, reaching no network and, on macOS, no launchd (launchctl print, which a prepare step with the network
// gets answers from), and the trust report says so.
func TestAPrepareStepWithItsNetworkOff(t *testing.T) {
	needSandbox(t)
	try := `perl -MIO::Socket::INET -e 'IO::Socket::INET->new(PeerAddr => "192.0.2.1:9", Timeout => 2) or print "$!"'`
	repo := newCodeRepo(t, map[string]string{
		CheckFile: `command = ["bash", "scripts/check.sh"]
timeout = "1m"
prepare = ["bash", "scripts/prepare.sh"]
keep = [".lake"]
`,
		"scripts/prepare.sh": "mkdir -p .lake\necho \"the network: $(" + try + ")\" > .lake/marker\n" +
			"if command -v launchctl >/dev/null && launchctl print gui/$(id -u) >/dev/null 2>&1; then " +
			"echo 'launchd answered' >> .lake/marker; else echo 'launchd silent' >> .lake/marker; fi\n",
		"scripts/check.sh": "cat .lake/marker\n",
		"src/answer.sh":    "answer() { echo 42; }\n",
	})
	b := repo.reviewer()
	b.cfg.PrepareNetwork = "off"
	task := b.submitForTest("t-1", repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } #\n")},
		"honest"))
	_, tr := verified(t, b, task)
	if tr.Check.Status != CheckPassed || !strings.Contains(tr.Check.Output, "launchd silent") ||
		!strings.Contains(tr.Check.Output, "the network: ") || strings.Contains(tr.Check.Output, "the network: \n") {
		t.Fatalf("check %+v", tr.Check)
	}
	if runtime.GOOS == "darwin" && !strings.Contains(tr.Check.Output, "not permitted") {
		t.Errorf("the prepare step wasn't refused the network: %q", tr.Check.Output)
	}
	if !strings.HasPrefix(tr.PrepareNetwork, "none: ") {
		t.Errorf("the trust report says the prepare step reaches %q", tr.PrepareNetwork)
	}
}

// TestTLSProbe is the program TestAPrepareStepChecksCertificates runs in a prepare step: with OAS_TLS_PROBE it fetches
// that address with Go's client, which checks the certificate through trustd, and prints the status. Run on its own,
// it does nothing.
func TestTLSProbe(t *testing.T) {
	url := os.Getenv("OAS_TLS_PROBE")
	if url == "" {
		return
	}
	r, err := (&http.Client{Timeout: 20 * time.Second}).Get(url)
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	r.Body.Close()
	fmt.Println("go:", r.Status)
	os.Exit(0)
}

// TestAPrepareStepChecksCertificates fetches an https address from a prepare step on macOS, with the system's curl,
// which asks the TrustEvaluationAgent, and with Go's client, which asks trustd: both check the certificate, so a
// prepare step fetches its dependencies. It needs the internet, and skips where curl outside the sandbox can't reach.
func TestAPrepareStepChecksCertificates(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Mach services a certificate check asks are macOS's")
	}
	needSandbox(t)
	const url = "https://example.com/"
	curl := exec.Command("/usr/bin/curl", "-sS", "--max-time", "20", "-o", "/dev/null", url)
	if out, err := curl.CombinedOutput(); err != nil {
		t.Skipf("no internet here: %v %s", err, out)
	}
	tree, tmp := checkDirs(t)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(tmp, "probe.test")
	if err := os.WriteFile(probe, self, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OAS_TLS_PROBE", url)
	script := `/usr/bin/curl -sS --max-time 20 -o /dev/null -w "curl: %{http_code}\n" "$OAS_TLS_PROBE" && ` +
		`"$0" -test.run='^TestTLSProbe$'`
	run := sandboxed(context.Background(), []string{"sh", "-c", script, probe}, tree, tmp, true, time.Minute,
		CheckDecl{Env: []string{"OAS_TLS_PROBE"}})
	if run.Status != CheckPassed || !strings.Contains(run.Output, "curl: 200\n") ||
		!strings.Contains(run.Output, "go: 200 OK\n") {
		t.Fatalf("a prepare step's certificate checks: %+v", run)
	}
}

// TestAKeptBuildGoesBackToAnOlderBase checks that a submission on a step main has moved on from is prepared on the
// build there is, and so is the next one on the head; and that once main is reset past the furthest step the build
// was at, it starts afresh, though the step it was last at is still main's.
func TestAKeptBuildGoesBackToAnOlderBase(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	b := repo.reviewer()
	change := func(id string) *state.GitChange {
		return repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } # " + id + "\n")}, id)
	}
	check := func(id string, g *state.GitChange, runs int) {
		t.Helper()
		task := b.submitForTest(id, g)
		task.Draw = &state.Draw{Verdicts: []state.Verdict{{By: "a2"}}} // an audit's, so an older base is reviewed
		_, tr := verified(t, b, task)
		want := strings.Repeat("prepared on a clean tree\n", runs) + "planted: no\n"
		if tr.Check.Status != CheckPassed || !strings.HasPrefix(tr.Check.Output, want) {
			t.Fatalf("%s: check %+v; want a pass printing %q", id, tr.Check, want)
		}
	}
	older, late := change("t-1"), change("t-4")
	repo.advance(b, map[string]string{"src/notes.txt": "a step\n"})
	check("t-2", change("t-2"), 1)
	check("t-1", older, 2)
	check("t-3", change("t-3"), 3)
	check("t-4", late, 4) // the build is back at the first step, but holds what the second's prepare made

	repo.reset(b, 1)
	check("t-5", change("t-5"), 1) // the build is already at this step, but the second, now undone, added to it
	repo.advance(b, map[string]string{"src/notes.txt": "a step in its place\n"})
	check("t-6", change("t-6"), 2)
}

// TestTheBridgeLogsHowAPrepareAndACheckEnd reads the bridge's log after a check that passed and one that failed: a
// prepare can take hours, and the report that says how it ended goes with its submission. The log has no output.
func TestTheBridgeLogsHowAPrepareAndACheckEnd(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	b := repo.reviewer()
	var logged bytes.Buffer
	b.log = log.New(&logged, "", 0)
	base := repo.steps[0].Head
	good := repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; } #\n")}, "right")
	bad := repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 41; }\n")}, "wrong")
	verified(t, b, b.submitForTest("t-1", good))
	verified(t, b, b.submitForTest("t-2", bad))
	want := regexp.MustCompile("^prepare on " + base + ": started, at most " + DefaultPrepareTimeout.String() + "\nprepare on " + base +
		`: passed \(exit 0\) after \d+s\ncheck of ` + regexp.QuoteMeta(checkKey(good)) +
		` in lib: passed \(exit 0\) after \d+s\ncheck of ` + regexp.QuoteMeta(checkKey(bad)) +
		` in lib: failed \(exit 1\) after \d+s\n$`)
	if !want.MatchString(logged.String()) {
		t.Fatalf("the log:\n%swant\n%s", logged.String(), want)
	}
}
