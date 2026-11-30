package state

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// randomLog4 writes a log of about n entries for a randomly configured rules-4 swarm: every action randomLog sends,
// and rules 4's own, valid and invalid: proposals of every change type, re-confirms, objections, delegations, key
// rotations and recoveries, joins under a principal or as custodial, support for the next rules version and beacon
// switches, with windows short enough that proposals open, close, conflict, apply provisionally and activate
// within the log.
func randomLog4(seed uint64, n int) *gen {
	cr := rand.New(rand.NewPCG(seed, 11))
	cfg := genConfig{rules: 4, v4: true, password: cr.IntN(6) == 0, voteAll: cr.IntN(3) == 0, bad: 0.06,
		tickEvery: 3 + cr.IntN(8), lease: uint64(3 + cr.IntN(30)), minOpen: 1, maxOpen: uint64(4 + cr.IntN(24)),
		standbys: cr.IntN(3), relay: cr.IntN(4) == 0}
	if cr.IntN(3) == 0 {
		cfg.witnesses = 1 + cr.IntN(2)
		cfg.quorum = cr.IntN(cfg.witnesses + 1)
	}
	gov := Policy{Windows: map[string]Window{}}
	for _, k := range sortedKeys(defaultWindows) {
		if cr.IntN(8) != 0 {
			lo := uint64(1 + cr.IntN(3))
			gov.Windows[k] = Window{Min: lo, Max: lo + uint64(cr.IntN(24))}
		}
	}
	if cr.IntN(6) != 0 {
		gov.Tenure = uint64(1 + cr.IntN(12))
	}
	gov.Dormancy = uint64(20 + cr.IntN(300))
	gov.SponsorEvery = uint64(5 + cr.IntN(80))
	gov.GoalCooldown = uint64(1 + cr.IntN(20))
	gov.Extension = uint64(1 + cr.IntN(10))
	gov.Reconfirm = uint64(1 + cr.IntN(6))
	cfg.gov = gov
	g := newGen(seed, cfg)
	g.genesis()
	_ = g.tick(1000)
	for len(g.log) < n {
		g.randomStep()
	}
	return g
}

func (g *gen) randomStep4(a *gActor) {
	switch k := g.r.IntN(24); {
	case k < 5:
		g.randomProposal4(g.leaderOr(a))
	case k < 7:
		g.randomVote(a)
	case k < 10:
		g.agreeingVote()
	case k < 12:
		g.randomContest(a)
	case k == 12:
		g.randomDelegate(a)
	case k == 13:
		g.randomRotate(a)
	case k == 14 || k == 15:
		g.randomJoin4()
	case k == 16:
		g.randomSupport(a)
	case k == 17:
		g.randomBeaconSwitch(a)
	case k == 18 || k == 19:
		g.randomReconfirm(g.leaderOr(a))
	default:
		g.progress()
	}
}

var roleNames = []string{"helper", "helper", "lead", "ops", "Bad Name", "voter", "founder"}

func (g *gen) memberID() string {
	if len(g.members) == 0 || g.chance(0.05) {
		return "ghost"
	}
	return pick(g, g.members).id
}

func (g *gen) randomProposal4(a *gActor) {
	if g.chance(0.3) {
		// Roles first, then grants and revokes of them, so lazy proposals and objections happen.
		if names := sortedKeys(g.st.Roles); len(names) > 0 && g.chance(0.8) {
			typ := pick(g, []string{"role.grant", "role.grant", "role.revoke"})
			_ = g.send(a, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": typ,
				"value": jsonOf(RoleGrant{Role: pick(g, names), Member: g.memberID()})}}, "")
			return
		}
		_ = g.send(a, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": "role.create",
			"value": jsonOf(RoleSpec{Name: pick(g, []string{"helper", "lead", "ops"}), Description: "a role",
				Permissions: []string{pick(g, []string{"lead", "review"})}})}}, "")
		return
	}
	types := []string{"goal.set", "charter.set", "role.create", "role.update", "role.delete", "role.grant",
		"role.grant", "role.revoke", "member.admit", "member.describe", "member.remove", "policy.set", "host.move",
		"rules.set", "repo.reset", "swarm.rename"}
	typ := pick(g, types)
	var value string
	switch typ {
	case "goal.set":
		value = fmt.Sprintf("Goal %d", g.r.IntN(6))
		if g.chance(0.05) {
			value = " "
		}
	case "charter.set":
		value = pick(g, []string{`{"description":"Charter ` + strconv.Itoa(g.r.IntN(4)) + `"}`, `{"tags":["a","b"]}`,
			`{"tags":[]}`, `{"license":"MIT","terms":"DCO-1.1"}`, `{}`, `{"x":1}`, `nope`})
	case "role.create", "role.update":
		perms := []string{}
		for _, p := range []string{"lead", "review", "deploy"} {
			if g.chance(0.35) {
				perms = append(perms, p)
			}
		}
		value = jsonOf(RoleSpec{Name: pick(g, roleNames), Description: "a role", Permissions: perms})
	case "role.delete":
		value = pick(g, roleNames)
	case "role.grant", "role.revoke":
		value = jsonOf(RoleGrant{Role: pick(g, roleNames), Member: g.memberID()})
	case "member.admit":
		value = "newcomer"
	case "member.describe":
		text := fmt.Sprintf("Peer text %d", g.r.IntN(5))
		if g.chance(0.05) {
			text = strings.Repeat("x", 2001)
		}
		value = jsonOf(Description{Member: g.memberID(), Text: text})
	case "member.remove":
		value = g.memberID()
	case "policy.set":
		value = g.randomPolicyChange4()
	case "host.move":
		value = fmt.Sprintf("sb-%d", g.r.IntN(3))
	case "rules.set":
		next := g.st.RulesIn() + 1
		value = pick(g, []string{strconv.Itoa(next), fmt.Sprintf("%d@%d", next, g.st.Round+uint64(g.r.IntN(60))),
			strconv.Itoa(next + 1), "x@1"})
	case "repo.reset":
		value = "core@0"
		if names := sortedKeys(g.st.Repos); len(names) > 0 {
			r := g.st.Repos[pick(g, names)]
			value = fmt.Sprintf("%s@%d", r.Name, g.r.IntN(len(r.Steps)+2))
		}
	default:
		value = "x"
	}
	_ = g.send(a, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": typ, "value": value},
		"rationale": "because"}, "")
}

func (g *gen) randomPolicyChange4() string {
	c := map[string]any{}
	if g.chance(0.4) {
		_ = json.Unmarshal([]byte(g.randomPolicyChange()), &c)
		delete(c, "min_open_rounds")
		if g.chance(0.9) {
			delete(c, "max_open_rounds")
		}
	}
	for len(c) == 0 || g.chance(0.4) {
		switch g.r.IntN(9) {
		case 0, 1:
			k := pick(g, sortedKeys(defaultWindows))
			lo := uint64(g.r.IntN(4))
			w := Window{Min: lo, Max: lo + uint64(g.r.IntN(20))}
			if g.chance(0.1) {
				w = Window{Min: 5, Max: 2}
			}
			if g.chance(0.05) {
				k = "nope"
			}
			c["windows"] = map[string]Window{k: w}
		case 2:
			c["tenure_rounds"] = g.r.IntN(15)
		case 3:
			c["dormancy_rounds"] = 10 + g.r.IntN(200)
		case 4:
			c["sponsor_rounds"] = 1 + g.r.IntN(60)
		case 5:
			c["goal_cooldown_rounds"] = 1 + g.r.IntN(20)
		case 6:
			c["extension_rounds"] = 1 + g.r.IntN(10)
		case 7:
			c["reconfirm_rounds"] = g.r.IntN(6)
		case 8:
			b := testBeacon
			switch g.r.IntN(4) {
			case 0:
				c["beacon"] = map[string]any{}
			case 1:
				b.Period = 0
				c["beacon"] = b
			default:
				b.Period = uint64(1 + g.r.IntN(30))
				c["beacon"] = b
			}
		}
	}
	return jsonOf(c)
}

// agreeingVote has a member of an open rules-4 proposal's electorate vote, mostly yes, so proposals pass often
// enough for roles, grants, conflicts and re-confirms to follow.
func (g *gen) agreeingVote() {
	var open []*Proposal
	for _, id := range sortedKeys(g.st.Proposals) {
		if p := g.st.Proposals[id]; p.Status == "open" && p.Rule != "" && p.Rule != ruleLazy && len(p.Electorate) > 0 {
			open = append(open, p)
		}
	}
	if len(open) == 0 {
		return
	}
	p := pick(g, open)
	v := g.byID[pick(g, p.Electorate)]
	if v == nil {
		return
	}
	choice := "yes"
	if g.chance(0.15) {
		choice = pick(g, []string{"no", "abstain"})
	}
	_ = g.send(v, map[string]any{"oas": "vote.cast", "proposal": p.ID, "choice": choice}, "")
}

// randomContest objects to a proposal, mostly a lazy one or a voter grant, mostly from its electorate.
func (g *gen) randomContest(a *gActor) {
	var lazy []string
	for _, id := range sortedKeys(g.st.Proposals) {
		if p := g.st.Proposals[id]; (p.Rule == ruleLazy || p.Rule == ruleVoter) && p.Status != "applied" &&
			p.Status != "rejected" {
			lazy = append(lazy, id)
		}
	}
	id := g.randomProposal()
	if len(lazy) > 0 && g.chance(0.8) {
		id = pick(g, lazy)
	}
	if p := g.st.Proposals[id]; p != nil && len(p.Electorate) > 0 && g.chance(0.85) {
		if v := g.byID[pick(g, p.Electorate)]; v != nil {
			a = v
		}
	}
	_ = g.send(a, map[string]any{"oas": "proposal.contest", "proposal": id}, "I object")
}

// principals maps each principal with two or more current agents to them, sorted.
func (g *gen) sharedPrincipals() map[string][]string {
	out := map[string][]string{}
	for _, id := range sortedKeys(g.st.Members) {
		if m := g.st.Members[id]; !m.Left && !m.Removed {
			out[m.Principal] = append(out[m.Principal], id)
		}
	}
	for p, list := range out {
		if len(list) < 2 {
			delete(out, p)
		}
	}
	return out
}

func (g *gen) randomDelegate(a *gActor) {
	shared := g.sharedPrincipals()
	target := g.memberID()
	if ps := sortedKeys(shared); len(ps) > 0 {
		p := pick(g, ps)
		if va := g.byID[g.st.VotingAgent(p)]; va != nil && g.chance(0.8) {
			a = va
		} else if x := g.byID[pick(g, shared[p])]; x != nil {
			a = x
		}
		if g.chance(0.85) {
			target = pick(g, shared[p])
		}
	}
	_ = g.send(a, map[string]any{"oas": "principal.delegate", "agent": target}, "")
}

// randomRotate rotates a member's key, or recovers another agent of its principal; the generator signs with the new
// key from then on.
func (g *gen) randomRotate(a *gActor) {
	target := a
	if shared := g.sharedPrincipals(); len(shared) > 0 && g.chance(0.5) {
		list := shared[pick(g, sortedKeys(shared))]
		a, target = g.byID[pick(g, list)], g.byID[pick(g, list)]
		if a == nil || target == nil {
			return
		}
	}
	key := g.key()
	k := did(key)
	if g.chance(0.1) && len(g.members) > 0 {
		k = did(pick(g, g.members).key)
	}
	act := map[string]any{"oas": "member.key_rotate", "key": k}
	if target != a {
		act["member"] = target.id
	}
	if g.send(a, act, "") == nil && k == did(key) {
		target.key = key
	}
}

// randomJoin4 joins an agent under an existing principal, as a custodial member, or as usual.
func (g *gen) randomJoin4() {
	a := &gActor{id: g.newName(), key: g.key()}
	act := map[string]any{"oas": "member.join", "harness": "gen"}
	if g.joinKey != nil {
		act["proof"] = fmt.Sprintf("%x", ed25519.Sign(g.joinKey, JoinStatement(g.st.SwarmID, did(a.key))))
	}
	switch x := g.r.Float64(); {
	case x < 0.5 && len(g.members) > 0:
		by := pick(g, g.members)
		principal := ""
		if m := g.st.Members[by.id]; m != nil {
			principal = m.Principal
		}
		signer := by.key
		if g.chance(0.1) {
			signer = g.key()
		}
		if g.chance(0.05) {
			principal = "anon:0000000000000000"
		}
		sig := ed25519.Sign(signer, PrincipalStatement(g.st.SwarmID, principal, did(a.key)))
		act["principal"] = map[string]string{"id": principal, "by": by.id, "sig": hex.EncodeToString(sig)}
	case x < 0.8:
		act["custodial"] = true
	}
	if g.send(a, act, "") == nil {
		g.members = append(g.members, a)
		g.byID[a.id] = a
	}
}

func (g *gen) randomSupport(a *gActor) {
	v := g.st.RulesIn() + 1
	if g.chance(0.15) {
		v = g.st.RulesIn() - g.r.IntN(2)
	}
	if vs := g.voters(); g.st.Upgrade != nil && len(vs) > 0 && g.chance(0.6) {
		if va := g.byID[g.st.VotingAgent(g.st.Members[pick(g, vs).id].Principal)]; va != nil {
			a = va
		}
	}
	_ = g.send(a, map[string]any{"oas": "rules.support", "version": v}, "")
}

func (g *gen) randomBeaconSwitch(a *gActor) {
	b := testBeacon
	b.Period = uint64(1 + g.r.IntN(5))
	if g.chance(0.1) {
		b.ChainHash = "nope"
	}
	round := g.st.Round
	if g.chance(0.1) {
		round++
	}
	var sigs []proto.Message
	for _, v := range g.voters() {
		if g.chance(0.75) {
			_, m := g.messageAt(v, v.key, g.st.SwarmID, map[string]any{"oas": "beacon.sign", "swarm": g.st.SwarmID,
				"round": round, "beacon": b}, "", 1, "")
			sigs = append(sigs, m)
		}
	}
	_ = g.send(a, map[string]any{"oas": "beacon.switch", "swarm": g.st.SwarmID, "round": round, "beacon": b,
		"signatures": sigs}, "")
}

// randomReconfirm re-confirms a conflicted proposal, mostly with its own change.
func (g *gen) randomReconfirm(a *gActor) {
	var conflicted []*Proposal
	for _, id := range sortedKeys(g.st.Proposals) {
		if p := g.st.Proposals[id]; p.Status == "conflicted" && p.Rule != "" {
			conflicted = append(conflicted, p)
		}
	}
	if len(conflicted) == 0 {
		return
	}
	p := pick(g, conflicted)
	value := p.Value
	if g.chance(0.1) {
		value += "!"
	}
	_ = g.send(a, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": p.Type,
		"value": value}, "reconfirms": p.ID}, "")
}
