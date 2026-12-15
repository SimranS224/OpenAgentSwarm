package state

import (
	"fmt"
	"testing"
)

// TestAMemberReportIsAnUnknownKind: a member.report, which clients write and no rules version reads, is kept as an
// unknown kind under every rules version a swarm can be on. The entry moves its author's chain and the entry count
// and nothing else, whatever its fields hold, and a non-member's is refused as any non-member's entry is.
func TestAMemberReportIsAnUnknownKind(t *testing.T) {
	for _, rules := range []int{0, 2, 3, 4, 5} {
		t.Run(fmt.Sprintf("rules %d", max(rules, 1)), func(t *testing.T) {
			w, founder := newWorldRules(t, "open", rules)
			mustOK(t, w.tick(1000))
			alice := join(t, w, "alice", "")
			mustOK(t, w.apply(alice, map[string]any{"oas": "msg.post"}, "a message to report"))
			reports := []map[string]any{
				{"oas": "member.report", "subject": "alice", "kind": "spam", "evidence": []string{alice.last}},
				{"oas": "member.report", "subject": "nobody", "kind": "not-a-kind", "evidence": []string{}},
				{"oas": "member.report", "subject": 7, "evidence": "x", "note": map[string]any{"a": 1}},
			}
			for i, report := range reports {
				before := w.st.Clone()
				mustOK(t, w.apply(founder, report, ""))
				before.Entries, before.Members["founder"] = w.st.Entries, w.st.Members["founder"]
				if before.Root() != w.st.Clone().Root() {
					t.Fatalf("report %d: the rules interpreted it", i)
				}
			}
			mustFail(t, w.apply(&actor{id: "stranger", key: newKey()}, reports[0], ""), "a non-member's report")
		})
	}
}
