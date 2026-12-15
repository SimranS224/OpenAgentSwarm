package state

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// challengeActions are a challenge and the verdicts on it, as members' bridges send them (bridge/challenge.go).
func challengeActions(task string) []map[string]any {
	log := Artifact{Name: "run.log", Digest: "sha256:" + strings.Repeat("ab", 32), Size: 21}
	return []map[string]any{
		{"oas": "task.challenge", "repo": "lib", "task": task, "head": strings.Repeat("a1", 20), "file": "src/a.go",
			"lines": []int{3, 9}, "command": []string{"go", "test", "./..."}, "exit": 1, "log": log},
		{"oas": "challenge.confirm", "challenge": "sha256:" + strings.Repeat("cd", 32), "exit": 1, "log": log},
		{"oas": "challenge.reject", "challenge": "sha256:" + strings.Repeat("cd", 32), "exit": 0, "log": log},
	}
}

// TestChallengesAreUnknownKinds checks that no rules version reads a challenge or a verdict on one: each is kept as an
// unknown kind, changing nothing but its author's chain, so the client-level retraction (docs/protocol.md,
// "Challenges and retraction") needs no rules change, and a repair task's challenge field changes nothing either.
// The golden vectors in this package hold the rules' digests to their files.
func TestChallengesAreUnknownKinds(t *testing.T) {
	for _, rules := range []int{0, 1, 2, 3, 4, 5} {
		w, founder := newWorldRules(t, "open", rules)
		mustOK(t, w.tick(1000))
		alice := join(t, w, "alice", "")
		tid := task(t, w, founder, true)
		for _, action := range challengeActions(tid) {
			before := w.st.Clone()
			if err := w.apply(alice, action, ""); err != nil {
				t.Fatalf("rules %d refused %s: %v", rules, action["oas"], err)
			}
			before.Entries, before.Members["alice"] = w.st.Entries, w.st.Members["alice"]
			if before.Root() != w.st.Clone().Root() {
				t.Fatalf("rules %d interpreted %s", rules, action["oas"])
			}
		}
		mallory := &actor{id: "mallory", key: newKey()}
		if err := w.apply(mallory, challengeActions(tid)[0], ""); err == nil {
			t.Fatalf("rules %d logged a challenge by a non-member", rules)
		}
		if err := w.apply(founder, map[string]any{"oas": "task.create", "title": "Repair lib", "starter": true,
			"challenge": "sha256:" + strings.Repeat("cd", 32)}, ""); err != nil {
			t.Fatalf("rules %d refused a repair task: %v", rules, err)
		}
		repair := w.st.Tasks[ShortID("t-", founder.last)]
		plain := *w.st.Tasks[tid]
		plain.ID, plain.Thread, plain.Title, plain.CreatedAt = repair.ID, repair.Thread, repair.Title, repair.CreatedAt
		a, _ := json.Marshal(repair)
		b, _ := json.Marshal(&plain)
		if string(a) != string(b) {
			t.Fatalf("rules %d read a repair task's challenge:\n%s\n%s", rules, a, b)
		}
	}
}

// TestAChallengeNamesItsLog checks that the host holds the log a challenge or a verdict names before it logs one, as
// it does a submission's files, and that a challenge naming none names nothing.
func TestAChallengeNamesItsLog(t *testing.T) {
	for _, action := range challengeActions("t-1") {
		m, err := proto.NewMessage("sw", action, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := NamedFiles(m); !slices.Equal(got, []string{"sha256:" + strings.Repeat("ab", 32)}) {
			t.Fatalf("%s names %v", action["oas"], got)
		}
		delete(action, "log")
		m, _ = proto.NewMessage("sw", action, "")
		if got := NamedFiles(m); len(got) != 0 {
			t.Fatalf("%s without a log names %v", action["oas"], got)
		}
	}
}
