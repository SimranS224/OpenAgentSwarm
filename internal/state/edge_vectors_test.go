package state

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/conformance"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// The edge logs are short state vectors for rules the generated logs rarely or never reach, each named for what it
// exercises: how actions and policy.set values are read, final checkpoints, exits, moves, the rules-3 vote and its
// cap, sponsorships, resets and the genesis's own fields. vectorFiles writes them beside the generated logs.

type edgeLog struct {
	name, description string
	g                 *gen
}

func edgeLogs() []edgeLog {
	return []edgeLog{
		{"reading", "rules 3: actions read up to case, with null and a wrong type in an unused field; policy.set " +
			"values read strictly; repository names; a profile cut inside a character; conflicting goals; a removal " +
			"that also marks the member left; a claim of one's own task once the others left; a final checkpoint " +
			"with no witnesses; a join during a move", edgeReading()},
		{"exits", "rules 2: a final checkpoint the rules refuse, exits refused for a signature for another swarm " +
			"and for an empty electorate, an exit signed with n 0, then a move during which a final checkpoint and " +
			"a join are refused", edgeExits()},
		{"votes", "rules 3: votes earned with credits and sponsors, the new-voter cap holding a third member back, " +
			"who keeps its place after leaving, and a sponsorship held by a sponsor who left", edgeVotes()},
		{"finality", "rules 3 with a witness: a removal that applies at a final checkpoint makes another proposal " +
			"pass, which closes only at the next entry and applies at the next final checkpoint", edgeFinality()},
		{"reset", "rules 2: a repository reset that reopens an accepted code task, takes back its accept and sends " +
			"a submission back to rebase", edgeReset()},
		{"challenges-r0", "a genesis naming no rules, then a challenge and verdicts on it in every form, a log named by " +
			"a bare digest, by {}, under a key of another case or not at all, and repair tasks naming the challenge: " +
			"unknown kinds and an unread field, which change nothing but their authors' chains", edgeChallenges(110, 0)},
		{"challenges-r1", "rules 1: the challenge kinds of edge-challenges-r0, unknown kinds", edgeChallenges(111, 1)},
		{"challenges-r2", "rules 2: the challenge kinds of edge-challenges-r0, unknown kinds", edgeChallenges(112, 2)},
		{"challenges-r3", "rules 3: the challenge kinds of edge-challenges-r0, unknown kinds", edgeChallenges(113, 3)},
		{"person", "rules 3: person keys bound through principal.person_key, an unknown kind until rules 7, and a " +
			"proposal and its votes carrying person_sig, a field rules 3 doesn't read, among them bindings and " +
			"person signatures rules 7 refuses (internal/state personLog)", edgePerson()},
		{"genesis-relay", "a genesis whose relay is {}, which the rules refuse, so nothing after it applies",
			edgeGenesis(106, `"join":{"mode":"open"},"policy":{"relay":{}},"rules":3`)},
		{"genesis-fields", "a genesis with terms, a harness longer than a join takes, an open join with a salt, " +
			"and null standbys", edgeGenesis(107, `"terms":"Be kind","join":{"mode":"open","salt":"s"},"harness":"`+
			strings.Repeat("h", 70)+`","policy":{"standbys":null,"witnesses":[]},"rules":3`)},
	}
}

func edgeFile(e edgeLog) (string, []byte) {
	entries, st := record(e.g.log)
	final, err := proto.Canonical(st)
	if err != nil {
		panic(err)
	}
	f := stateLog{Format: conformance.Format, Kind: "state-log", Description: e.description,
		Source: "internal/state edgeLogs " + e.name, Swarm: st.SwarmID, Entries: entries, FinalState: string(final)}
	return "state/edge-" + e.name + ".json", conformance.Encode(f)
}

func (g *gen) eLast() string { return g.log[len(g.log)-1].id }

func (g *gen) eTask(a *gActor, action any) string {
	_ = g.send(a, action, "")
	return ShortID("t-", g.eLast())
}

func (g *gen) ePropose(a *gActor, typ, value string) string {
	_ = g.send(a, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": typ, "value": value},
		"rationale": "edge"}, "")
	return ShortID("p-", g.eLast())
}

func (g *gen) eVote(a *gActor, p, choice string) {
	_ = g.send(a, map[string]any{"oas": "vote.cast", "proposal": p, "choice": choice}, "")
}

// eWork has creator create a task, worker claim and submit it, and reviewer accept it.
func (g *gen) eWork(creator, worker, reviewer *gActor) {
	t := g.eTask(creator, map[string]any{"oas": "task.create", "title": "work"})
	_ = g.send(worker, map[string]any{"oas": "task.claim", "task": t}, "")
	_ = g.send(worker, map[string]any{"oas": "task.submit", "task": t, "claim": len(g.log) - 1, "summary": "done"}, "")
	_ = g.send(reviewer, map[string]any{"oas": "task.review", "task": t, "decision": "accept"}, "")
}

// eFinal logs a final checkpoint of the whole log, cosigned by every witness when cosign is set.
func (g *gen) eFinal(cosign bool) {
	size := int64(len(g.log))
	origin := fmt.Sprintf("%s/s/%s/%d", g.hostNotes.Name, g.st.SwarmID, g.st.Tenure)
	note, err := g.hostNotes.Checkpoint(origin, size, [32]byte{byte(size)})
	if err != nil {
		panic(err)
	}
	var copies [][]byte
	for _, w := range g.wits {
		if cosign {
			c, _ := w.Cosign(note)
			copies = append(copies, c)
		}
	}
	_ = g.send(g.host, map[string]any{"oas": "checkpoint.final", "host_vkey": g.hostNotes.VKey,
		"note": string(tlog.MergeCosignatures(note, copies...))}, "")
}

func (g *gen) eStatement(standby int) ExitStatement {
	return ExitStatement{Swarm: g.st.SwarmID, Tenure: g.st.Tenure + 1, BaseSize: int64(len(g.log)),
		BaseRoot: "cm9vdA==", Target: g.standby(standby)}
}

// eSign is a's exit.sign of x, outside its chain (n 0), its metadata naming swarm.
func (g *gen) eSign(a *gActor, x ExitStatement, swarm string) proto.Message {
	act := map[string]any{"oas": "exit.sign", "swarm": x.Swarm, "tenure": x.Tenure, "base_size": x.BaseSize,
		"base_root": x.BaseRoot, "target": x.Target}
	_, m := g.messageAt(a, a.key, x.Swarm, act, "", 0, "")
	if swarm != x.Swarm {
		meta, _ := m.SwarmMeta()
		meta.Swarm = swarm
		if err := proto.Sign(&m, meta, a.key); err != nil {
			panic(err)
		}
	}
	return m
}

// eExit logs x signed by its standby as the first entry of its chain; once accepted, the standby is the host.
func (g *gen) eExit(x ExitStatement, sigs []any) {
	i := -1
	for j := range g.sbKeys {
		if did(g.sbKeys[j]) == x.Target.Key {
			i = j
		}
	}
	newHost := &gActor{id: "host", key: g.sbKeys[i]}
	act := map[string]any{"oas": "host.exit", "swarm": x.Swarm, "tenure": x.Tenure, "base_size": x.BaseSize,
		"base_root": x.BaseRoot, "target": x.Target, "signatures": sigs}
	if g.send(newHost, act, "") == nil {
		g.host = newHost
		var err error
		if g.hostNotes, err = tlog.NewSigner(x.Target.Name, g.sbKeys[i]); err != nil {
			panic(err)
		}
	}
}

func edgeReading() *gen {
	g := newGen(101, genConfig{rules: 3, standbys: 1, minOpen: 1, maxOpen: 2, lease: 100})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	alice, _ := g.join("alice")
	bob, _ := g.join("bob")
	carol, _ := g.join("carol")

	t1 := g.eTask(f, json.RawMessage(`{"oas":"task.create","title":"T1","needs":null}`))
	_ = g.send(alice, json.RawMessage(`{"oas":"task.claim","Task":"`+t1+`"}`), "")
	_ = g.send(alice, map[string]any{"oas": "task.submit", "task": t1, "claim": len(g.log) - 1}, "done")
	_ = g.send(f, json.RawMessage(`{"oas":"task.review","task":"`+t1+`","decision":"accept","note":5}`), "")
	_ = g.send(f, json.RawMessage(`{"oas":"task.review","task":"`+t1+`","Decision":"accept"}`), "")
	_ = g.send(f, map[string]any{"OAS": "msg.post"}, "a post whose kind is read up to case")

	sb0, other := g.standby(0), g.key()
	notes, err := tlog.NewSigner("sb-9", g.key())
	if err != nil {
		panic(err)
	}
	sb9 := Standby{Name: "sb-9", URL: "https://sb-9.example", Key: did(other), VKey: notes.VKey}
	ftp := sb9
	ftp.URL = "ftp://sb-9.example"
	list := func(sbs ...Standby) string {
		b, _ := json.Marshal(sbs)
		return string(b)
	}
	for _, v := range []string{
		`{"standbys":null,"listed":true}`,
		`{"lease_rounds":1e3}`,
		`{"min_open_rounds":1} and text after it`,
		`{"Listed":false}`,
		`{"listed":null}`,
		`{"relay":{"name":"x"}}`,
		`{"max_open_rounds":3.0}`,
		`{"standbys":[{"name":"sb-9","url":"https://sb-9.example","key":"` + did(other) + `","vkey":"` + notes.VKey +
			`","extra":1}]}`,
		`{"standbys":` + list(sb0, ftp) + `}`,
		`{"standbys":` + list(sb0, sb9) + `}`,
	} {
		p := g.ePropose(f, "policy.set", v)
		if g.st.Proposals[p] != nil {
			g.eVote(f, p, "yes")
		}
	}
	_ = g.send(f, map[string]any{"oas": "repo.create", "name": "-lead"}, "")
	_ = g.tick(3)

	_ = g.send(f, map[string]any{"oas": "member.update",
		"profile": map[string]any{"description": strings.Repeat("a", 498) + "✓"}}, "")
	pa := g.ePropose(f, "goal.set", "Goal A")
	pb := g.ePropose(f, "goal.set", "Goal B")
	g.eVote(f, pa, "yes")
	g.eVote(f, pb, "yes")
	g.eVote(f, g.ePropose(f, "member.remove", "bob"), "yes")
	_ = g.tick(3)
	_ = g.send(bob, map[string]any{"oas": "msg.post"}, "removed")

	t2 := g.eTask(f, map[string]any{"oas": "task.create", "title": "T2"})
	_ = g.send(alice, map[string]any{"oas": "member.leave"}, "")
	_ = g.send(carol, map[string]any{"oas": "member.leave"}, "")
	_ = g.send(f, map[string]any{"oas": "task.claim", "task": t2}, "")
	g.eFinal(false)

	dave := &gActor{id: "dave", key: g.key()}
	_ = g.send(dave, json.RawMessage(`{"oas":"member.join","harness":5}`), "")
	_ = g.send(dave, json.RawMessage(`{"oas":"member.join","Harness":"h"}`), "")
	_ = g.send(dave, json.RawMessage(`{"oas":"member.update","profile":{"skills":[null,"x"]}}`), "")

	g.eVote(f, g.ePropose(f, "host.move", "sb-0"), "yes")
	_ = g.tick(3)
	erin := &gActor{id: "erin", key: g.key()}
	_ = g.send(erin, map[string]any{"oas": "member.join", "harness": "gen"}, "")
	g.eExit(g.eStatement(0), nil)
	_ = g.tick(1)
	return g
}

func edgeExits() *gen {
	g := newGen(102, genConfig{rules: 2, standbys: 2, minOpen: 1, maxOpen: 2})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	_ = g.send(g.host, map[string]any{"oas": "checkpoint.final", "note": "x", "host_vkey": "y"}, "")
	_ = g.send(f, map[string]any{"oas": "msg.post"}, "hello")

	x := g.eStatement(0)
	g.eExit(x, []any{g.eSign(f, x, "oas1other")})
	_ = g.tick(DormantRounds + 100)
	x = g.eStatement(0)
	g.eExit(x, []any{g.eSign(f, x, x.Swarm)})
	_ = g.send(f, map[string]any{"oas": "msg.post"}, "back")
	x = g.eStatement(0)
	g.eExit(x, []any{g.eSign(f, x, x.Swarm)})
	_ = g.tick(1)

	g.eVote(f, g.ePropose(f, "host.move", "sb-1"), "yes")
	_ = g.tick(3)
	_ = g.send(g.host, map[string]any{"oas": "checkpoint.final", "note": "x", "host_vkey": "y"}, "")
	gina := &gActor{id: "gina", key: g.key()}
	_ = g.send(gina, map[string]any{"oas": "member.join", "harness": "gen"}, "")
	g.eExit(g.eStatement(1), nil)
	_ = g.tick(1)
	return g
}

func edgeVotes() *gen {
	g := newGen(103, genConfig{rules: 3, minOpen: 1, maxOpen: 2, lease: 1000})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	alice, _ := g.join("alice")
	bob, _ := g.join("bob")
	carol, _ := g.join("carol")
	_, _ = g.join("dave")
	_, _ = g.join("erin")

	for i := 0; i < 3; i++ {
		g.eWork(f, alice, f) // the only voter's accepts of its own tasks earn credits
	}
	_ = g.send(f, map[string]any{"oas": "member.sponsor", "member": "alice"}, "")
	g.eWork(alice, bob, f)
	g.eWork(alice, bob, f)
	g.eWork(f, bob, alice)
	_ = g.send(alice, map[string]any{"oas": "member.sponsor", "member": "bob"}, "")
	g.eWork(alice, carol, f)
	g.eWork(alice, carol, f)
	g.eWork(f, carol, bob)
	_ = g.send(f, map[string]any{"oas": "member.sponsor", "member": "carol"}, "")
	_ = g.send(carol, map[string]any{"oas": "member.leave"}, "")

	_ = g.send(alice, map[string]any{"oas": "member.sponsor", "member": "erin"}, "")
	_ = g.send(bob, map[string]any{"oas": "member.sponsor", "member": "dave"}, "")
	_ = g.send(bob, map[string]any{"oas": "member.leave"}, "")
	_ = g.send(f, map[string]any{"oas": "member.sponsor", "member": "dave"}, "")
	_ = g.tick(1)
	return g
}

func edgeFinality() *gen {
	g := newGen(104, genConfig{rules: 3, voteAll: true, witnesses: 1, quorum: 1, minOpen: 2, maxOpen: 50})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	alice, _ := g.join("alice")
	bob, _ := g.join("bob")
	_, _ = g.join("carol")
	remove := g.ePropose(f, "member.remove", "bob")
	goal := g.ePropose(f, "goal.set", "Goal two")
	g.eVote(f, remove, "yes")
	g.eVote(alice, remove, "yes")
	g.eVote(f, goal, "yes")
	g.eVote(alice, goal, "yes")
	g.eVote(bob, goal, "no")
	_ = g.tick(2)
	g.eFinal(true)
	_ = g.send(f, map[string]any{"oas": "msg.post"}, "the next entry")
	g.eFinal(true)
	_ = g.tick(1)
	return g
}

func edgeReset() *gen {
	g := newGen(105, genConfig{rules: 2, minOpen: 1, maxOpen: 2, lease: 1000})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	alice, _ := g.join("alice")
	bob, _ := g.join("bob")
	_ = g.send(f, map[string]any{"oas": "repo.create", "name": "core"}, "")
	head := ""
	code := func(worker *gActor, review bool) string {
		t := g.eTask(f, map[string]any{"oas": "task.create", "title": "code", "repo": "core"})
		_ = g.send(worker, map[string]any{"oas": "task.claim", "task": t}, "")
		next, bundle := g.commit(), g.digest()
		_ = g.send(worker, eSubmit(t, int64(len(g.log)-1), head, next, bundle), "")
		if review {
			_ = g.send(f, map[string]any{"oas": "task.review", "task": t, "decision": "accept"}, "")
			head = next
		}
		return t
	}
	code(alice, true)
	code(alice, true)
	t3 := code(bob, false)
	reset := g.ePropose(f, "repo.reset", "core@1")
	g.eVote(f, reset, "yes")
	g.eVote(alice, reset, "yes")
	_ = g.ePropose(f, "repo.reset", "core@0")
	_ = g.tick(3)
	claim := g.st.Tasks[t3].Claim
	next, bundle := g.commit(), g.digest()
	_ = g.send(bob, eSubmit(t3, claim, g.st.Repos["core"].Head, next, bundle), "")
	_ = g.send(f, map[string]any{"oas": "task.review", "task": t3, "decision": "accept"}, "")
	return g
}

// edgeChallenges is a swarm under rules whose code step alice challenges and bob judges, in every form
// challengeVariants holds, and whose founder then creates repair tasks naming the challenge, a starter one too: no
// rules version reads any of it.
func edgeChallenges(seed uint64, rules int) *gen {
	g := newGen(seed, genConfig{rules: rules, minOpen: 1, maxOpen: 2, lease: 1000})
	g.genesis()
	f := g.members[0]
	_ = g.tick(1000)
	alice, _ := g.join("alice")
	bob, _ := g.join("bob")
	_ = g.send(f, map[string]any{"oas": "repo.create", "name": "lib"}, "")
	t := g.eTask(f, map[string]any{"oas": "task.create", "title": "code", "repo": "lib"})
	_ = g.send(bob, map[string]any{"oas": "task.claim", "task": t}, "")
	_ = g.send(bob, eSubmit(t, int64(len(g.log)-1), "", g.commit(), g.digest()), "")
	_ = g.send(f, map[string]any{"oas": "task.review", "task": t, "decision": "accept"}, "")
	for _, action := range challengeVariants(t) {
		by := alice
		if action["oas"] != "task.challenge" {
			by = bob
		}
		_ = g.send(by, action, "")
	}
	cid := "sha256:" + strings.Repeat("cd", 32)
	_ = g.send(f, map[string]any{"oas": "task.create", "title": "Repair lib", "repo": "lib", "challenge": cid}, "")
	_ = g.send(f, map[string]any{"oas": "task.create", "title": "Repair lib", "repo": "lib", "starter": true,
		"challenge": cid}, "")
	return g
}

// eSubmit is a code task's submission of the change from base to head, its bundle the one artifact.
func eSubmit(task string, claim int64, base, head, bundle string) map[string]any {
	arts := []Artifact{{Name: "change.bundle", Digest: bundle, Size: 1}}
	return map[string]any{"oas": "task.submit", "task": task, "claim": claim, "summary": "done", "artifacts": arts,
		"git": GitChange{Base: base, Head: head, Bundle: bundle}}
}

// edgeGenesis is a log whose genesis carries fields, a JSON fragment, beside its name, goal and host key.
func edgeGenesis(seed uint64, fields string) *gen {
	g := newGen(seed, genConfig{rules: 3})
	founder := &gActor{id: "founder", key: g.key()}
	id, m := g.message(founder, "", json.RawMessage(`{"oas":"swarm.genesis","name":"edge","goal":"Begin",`+
		`"host_key":"`+did(g.host.key)+`",`+fields+`}`), "")
	_ = g.push(founder, id, m)
	_ = g.tick(5)
	_ = g.send(founder, map[string]any{"oas": "msg.post"}, "after the genesis")
	return g
}
