package main

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMadeUpAgentIDs checks the names join makes up for an agent given none: the harness, an adjective, a noun and
// four random base32 characters, an id the rules take.
func TestMadeUpAgentIDs(t *testing.T) {
	shape := regexp.MustCompile(`^(cc|cx|hm|agent)-[a-z]+-[a-z]+-[a-z2-7]{4}$`)
	id := regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`) // the rules' agentIDRe
	tails := map[string]bool{}
	for _, h := range []string{"claude-code", "codex", "hermes", "none", "", "other"} {
		for range 20 {
			a := defaultAgentID(h)
			if !shape.MatchString(a) || !id.MatchString(a) {
				t.Fatalf("made up %q for %q", a, h)
			}
			tails[a[len(a)-4:]] = true
		}
	}
	if len(tails) < 100 {
		t.Errorf("120 made-up names have only %d different tails", len(tails))
	}
}

// TestJoinRetriesATakenMadeUpName joins under a made-up name another member already has: join makes up another and
// joins under it, saying so, and leaves nothing of the first behind. A name the person chose is never changed: join
// reports the clash.
func TestJoinRetriesATakenMadeUpName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OAS_HOME", t.TempDir())
	managedSettings(t, "")
	link := testSwarm(t, "otter-facts")
	draws := [][]byte{{0, 0, 0, 0, 0, 0}, {0, 0, 0, 0, 0, 0}, {1, 2, 3, 4, 5, 6}}
	made := 0
	nameRand = func(b []byte) (int, error) {
		copy(b, draws[min(made, len(draws)-1)])
		made++
		return len(b), nil
	}
	t.Cleanup(func() { nameRand = rand.Read })
	taken := defaultAgentID("none")
	join := func(args ...string) (string, error) {
		t.Helper()
		t.Setenv("HOME", t.TempDir())
		t.Setenv("OAS_HOME", t.TempDir())
		return captureStdout(t, func() error {
			return runJoin(append([]string{link, "--yes", "--no-start", "--harness", "none"}, args...))
		})
	}
	if _, err := join("--agent", taken); err != nil {
		t.Fatalf("the first member, named %s: %v", taken, err)
	}

	out, err := join()
	if err != nil {
		t.Fatalf("a made-up name the swarm has: %v\n%s", err, out)
	}
	if made != 3 {
		t.Fatalf("made up %d names, want 2 for this join", made-1)
	}
	again := defaultAgentID("none")
	if again == taken {
		t.Fatal("the test's draws make up one name twice")
	}
	if !strings.Contains(out, "The name made up for your agent, "+taken+", is taken in otter-facts; joining as "+
		again+" instead") ||
		!strings.Contains(out, "Joined otter-facts as "+again) {
		t.Errorf("join doesn't say it took another name:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(membershipDir("otter-facts", again), "config.json")); err != nil {
		t.Errorf("no membership under the new name: %v", err)
	}
	if _, err := os.Stat(membershipDir("otter-facts", taken)); !os.IsNotExist(err) {
		t.Errorf("the refused name's folder is left: %v", err)
	}

	made = 0
	out, err = join("--agent", taken)
	if err == nil || !strings.Contains(err.Error(), `agent id "`+taken+`" is taken`) ||
		!strings.Contains(err.Error(), "join again with another --agent") {
		t.Fatalf("a name the person chose that the swarm has: %v, want the clash reported\n%s", err, out)
	}
	if made != 0 || strings.Contains(out, "joining as") {
		t.Errorf("join changed a name the person chose:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("OAS_HOME"), "swarms")); !os.IsNotExist(err) {
		t.Errorf("a refused join left what it made: %v", err)
	}
}
