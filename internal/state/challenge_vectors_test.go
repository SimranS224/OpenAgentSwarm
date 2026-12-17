package state

import "strings"

// unknownKindVectors are the rules-4, rules-5 and rules-6 vectors of challengeVariants: a challenge and the verdicts
// on it in every form, and repair tasks naming it, which the rules keep as unknown kinds and an unread field, changing
// nothing but their authors' chains.
func unknownKindVectors(rules int) func() []vector {
	return func() []vector {
		return []vector{
			{"challenges/every form of a challenge and a verdict is an unknown kind", func(c *vctx) {
				v := c.world("all", 2)
				switch rules {
				case 5:
					v, _ = c.world5("all", 2)
				case 6:
					v = c.world("all", 2, func(g *Genesis) { g.Rules = 6 })
				}
				f, alice, bob := v.founder, v.by["m00"], v.by["m01"]
				mustOK(c.t, v.apply(f, map[string]any{"oas": "task.create", "title": "Do a thing"}, ""))
				tid := ShortID("t-", f.last)
				for _, action := range challengeVariants(tid) {
					by := alice
					if action["oas"] != "task.challenge" {
						by = bob
					}
					before := v.st.Clone()
					if err := v.apply(by, action, ""); err != nil {
						c.t.Fatalf("rules %d refused %v: %v", rules, action, err)
					}
					had, has := before.Members[by.id], v.st.Members[by.id]
					before.Entries, had.N, had.Last, had.LastActive = v.st.Entries, has.N, has.Last, has.LastActive
					if before.Root() != v.st.Clone().Root() {
						c.t.Fatalf("rules %d interpreted %v", rules, action)
					}
				}
				mustOK(c.t, v.apply(f, map[string]any{"oas": "repo.create", "name": "lib"}, ""))
				cid := "sha256:" + strings.Repeat("cd", 32)
				for _, starter := range []bool{false, true} {
					mustOK(c.t, v.apply(f, map[string]any{"oas": "task.create", "title": "Repair lib", "repo": "lib",
						"starter": starter, "challenge": cid}, ""))
					if r := v.st.Tasks[ShortID("t-", f.last)]; r.Repo != "lib" || r.Starter != starter {
						c.t.Fatalf("rules %d: the repair task is %+v", rules, r)
					}
				}
			}},
		}
	}
}
