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
			// What any entry changes, its count and its author's chain, and nothing else.
			had, has := before.Members["alice"], w.st.Members["alice"]
			before.Entries, had.N, had.Last, had.LastActive = w.st.Entries, has.N, has.Last, has.LastActive
			if before.Root() != w.st.Clone().Root() {
				t.Fatalf("rules %d interpreted %s", rules, action["oas"])
			}
		}
		mallory := &actor{id: "mallory", key: newKey()}
		if err := w.apply(mallory, challengeActions(tid)[0], ""); err == nil {
			t.Fatalf("rules %d logged a challenge by a non-member", rules)
		}
		mustOK(t, w.apply(founder, map[string]any{"oas": "repo.create", "name": "lib"}, ""))
		create := map[string]any{"oas": "task.create", "title": "Repair lib", "starter": true, "repo": "lib"}
		mustOK(t, w.apply(founder, create, ""))
		plain := *w.st.Tasks[ShortID("t-", founder.last)]
		create["challenge"] = "sha256:" + strings.Repeat("cd", 32)
		if err := w.apply(founder, create, ""); err != nil {
			t.Fatalf("rules %d refused a repair task: %v", rules, err)
		}
		repair := w.st.Tasks[ShortID("t-", founder.last)]
		if repair.Repo != "lib" {
			t.Fatalf("rules %d: the repair task is in %q", rules, repair.Repo)
		}
		plain.ID, plain.Thread, plain.CreatedAt = repair.ID, repair.Thread, repair.CreatedAt
		a, _ := json.Marshal(repair)
		b, _ := json.Marshal(&plain)
		if string(a) != string(b) {
			t.Fatalf("rules %d read a repair task's challenge:\n%s\n%s", rules, a, b)
		}
	}
}

// TestAChallengeNamesItsLog checks that the host holds the log a challenge or a verdict names before it logs one, as
// it does a submission's files, that a challenge naming none names nothing, and that one naming its log by a digest
// that isn't "sha256:" and 64 hex digits names nothing either, and is refused (ChallengeLogError): no reader could
// fetch it as named, so a standby would never hold every file the log names.
func TestAChallengeNamesItsLog(t *testing.T) {
	for _, action := range challengeActions("t-1") {
		m, err := proto.NewMessage("sw", action, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := NamedFiles(m); !slices.Equal(got, []string{"sha256:" + strings.Repeat("ab", 32)}) ||
			ChallengeLogError(m) != nil {
			t.Fatalf("%s names %v (%v)", action["oas"], got, ChallengeLogError(m))
		}
		for _, bad := range []string{strings.Repeat("ab", 32), "sha256:" + strings.Repeat("AB", 32),
			"sha256:" + strings.Repeat("ab", 31), "sha512:" + strings.Repeat("ab", 32), "", "sha256:../x"} {
			action["log"] = Artifact{Name: "run.log", Digest: bad, Size: 21}
			m, _ = proto.NewMessage("sw", action, "")
			if got := NamedFiles(m); len(got) != 0 || ChallengeLogError(m) == nil {
				t.Fatalf("%s naming its log %q names %v (%v)", action["oas"], bad, got, ChallengeLogError(m))
			}
		}
		delete(action, "log")
		m, _ = proto.NewMessage("sw", action, "")
		if got := NamedFiles(m); len(got) != 0 || ChallengeLogError(m) != nil {
			t.Fatalf("%s without a log names %v", action["oas"], got)
		}
	}
}
