package state

import (
	"fmt"
	"slices"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// The red-team vectors attack rules 5's vouching and seats with what a sybil farm, a ring of insiders or a careless
// voucher can do through the real rules (docs/rules-5/red-team-sybil.md). Each holds the bound sybil.md states; the
// ones named in that file's "Broke" rows failed before their fix.

func vouchRedTeamVectors() []vector {
	return []vector{
		{"redteam/a-ring-grows-in-a-straight-line", func(c *vctx) {
			v := c.vouchedCore(8, 2)
			ring, sybils := v.m[:2], v.m[2:]
			count := func() int {
				n := 0
				for _, s := range sybils {
					if v.st.Members[s.id].Vouched {
						n++
					}
				}
				return n
			}
			for period := 1; period <= 3; period++ {
				for _, s := range sybils[2*(period-1) : 2*period] {
					mustOK(c.t, v.vouch(ring[0], s))
					mustOK(c.t, v.vouch(ring[1], s))
				}
				if period < 3 {
					// The two just vouched can't vouch before established_rounds; the ring has nothing left.
					next := sybils[2*period]
					mustFailWith(c.t, v.vouch(sybils[2*period-1], next), "a principal vouches once it votes")
					mustFailWith(c.t, v.vouch(ring[0], next), "no vouches left")
				}
				if got := count(); got != 2*period {
					c.t.Fatalf("period %d: %d sybils vouched, want %d", period, got, 2*period)
				}
				v.establish()
				ring = sybils[2*(period-1) : 2*period]
			}
			// Neither a fresh key nor a fresh agent gives an exhausted principal its vouches back.
			first := v.m[0]
			fresh := proto.NewKey()
			mustOK(c.t, v.apply(first, v.rotation(first, "", fresh), ""))
			first.key = fresh
			late := v.join("late")
			mustFailWith(c.t, v.vouch(first, late), "no vouches left")
			second := v.joinUnder("m00-b", first)
			mustOK(c.t, v.apply(first, map[string]any{"oas": "principal.delegate", "agent": second.id}, ""))
			mustFailWith(c.t, v.vouch(second, late), "no vouches left")
		}},
		{"redteam/a-lone-established-principal-vouches-within-its-budget", func(c *vctx) {
			v := c.vouchedCore(4, 1)
			insider := v.m[0]
			mustOK(c.t, v.apply(v.founder, map[string]any{"oas": "member.leave"}, ""))
			// With the founder gone, the insider is the only established principal, and its vouch alone suffices, as
			// the founder's did: for its budget, no more.
			mustOK(c.t, v.vouch(insider, v.m[1]))
			mustOK(c.t, v.vouch(insider, v.m[2]))
			v.vouched(true, v.m[1], v.m[2])
			mustFailWith(c.t, v.vouch(insider, v.m[3]), "no vouches left")
			mustFailWith(c.t, v.vouch(v.m[1], v.m[3]), "a principal vouches once it votes")
			v.establish()
			mustOK(c.t, v.vouch(v.m[1], v.m[3]))
			v.vouched(false, v.m[3]) // three established now: two vouches
		}},
		{"redteam/a-removed-vouchee-rejoins-with-nothing", func(c *vctx) {
			v := c.vouchedCore(4, 2)
			a, b, s := v.m[0], v.m[1], v.m[2]
			mustOK(c.t, v.vouch(a, s))
			mustOK(c.t, v.vouch(b, s))
			v.pass(v.founder, "member.remove", s.id)
			again := v.join("m02-again")
			v.vouched(false, again)
			mustFailWith(c.t, v.vouch(a, again), "no vouches left")
			mustFailWith(c.t, v.vouch(b, again), "no vouches left")
			mustOK(c.t, v.vouch(v.founder, again)) // one of the two it needs
			v.vouched(false, again)
			v.tickBy(c.r(DefaultTenure))
			pid := v.open(v.founder, "member.remove", v.m[3].id)
			if slices.Contains(v.p(pid).Electorate, again.id) {
				c.t.Fatal("the rejoined vouchee has a seat in a removal")
			}
		}},
		{"redteam/a-vouchee-that-leaves-spares-its-voucher", func(c *vctx) {
			v := c.vouchedCore(4, 2)
			a, s := v.m[0], v.m[2]
			mustOK(c.t, v.vouch(a, s))
			mustOK(c.t, v.apply(s, map[string]any{"oas": "member.leave"}, ""))
			// Only a current member can be removed, so no bond follows a vouchee that left: the voucher keeps the
			// vouch it has left. It spent the one it gave.
			_, err := v.propose(v.founder, "member.remove", s.id)
			mustFailWith(c.t, err, "no current member")
			if left := v.st.VouchesLeft(v.st.Members[a.id].Principal); left != 1 {
				c.t.Fatalf("%d vouches left, want 1", left)
			}
		}},
		{"redteam/a-lent-mark-holds-one-seat", func(c *vctx) {
			v := c.vouchedCore(3, 1)
			p := v.m[0]
			lent := []*actor{p}
			for i := range 3 {
				lent = append(lent, v.joinUnder(fmt.Sprintf("m00-%d", i), p))
			}
			v.vouched(true, lent...)
			v.tickBy(c.r(DefaultTenure))
			v.post(append([]*actor{v.founder}, lent...)...)
			for _, typ := range []string{"goal.set", "member.remove"} {
				value := "Grow"
				if typ == "member.remove" {
					value = v.m[1].id
				}
				pid := v.open(v.founder, typ, value)
				n := 0
				for _, a := range lent {
					if slices.Contains(v.p(pid).Electorate, a.id) {
						n++
					}
				}
				if n != 1 {
					c.t.Fatalf("a principal with %d agents holds %d seats in a %s", len(lent), n, typ)
				}
			}
			// An exit counts principals: the founder's and the lending one, however many agents sign for it.
			if got := v.st.ExitElectorate(); len(got) != 2 {
				c.t.Fatalf("exit electorate %v, want two principals", got)
			}
			if sum, ok := v.st.ElectorateSummary(); !ok || sum.Count != 2 {
				c.t.Fatalf("electorate leaf %+v, want two principals", sum)
			}
		}},
		{"redteam/the-bond-takes-the-founders-vouches", func(c *vctx) {
			v := c.vouchWorld(3)
			mustOK(c.t, v.vouch(v.founder, v.m[0]))
			v.pass(v.founder, "member.remove", v.m[0].id)
			// A vouchee who deceived the founder and is removed takes the founder's vouches, which had no limit, and
			// in a swarm's first established_rounds no one else vouches: newcomers wait in the third until the
			// founder's other vouchees are established. sybil.md's bond, as built; the report proposes otherwise.
			mustFailWith(c.t, v.vouch(v.founder, v.m[1]), "no vouches left")
			if v.st.VouchesLeft(v.st.Members["founder"].Principal) != 0 {
				c.t.Fatal("the founder kept its vouches")
			}
		}},
		{"redteam/undo-a-vouch-that-marks-a-principal", func(c *vctx) {
			v := c.vouchedCore(3, 2)
			s := v.m[2]
			second := v.joinUnder("m02-b", s)
			mustOK(c.t, v.vouch(v.m[0], s))
			root := v.st.Root()
			id, m := v.m[1].msg(c.t, v.st.SwarmID, map[string]any{"oas": "member.vouch", "member": s.id}, "")
			if _, err := v.st.Tentative(v.index, id, m); err != nil {
				c.t.Fatal(err)
			}
			v.vouched(true, s, second)
			v.st.Undo()
			if got := v.st.Root(); got != root {
				c.t.Fatalf("root after an undone vouch %s, want %s", got, root)
			}
			v.vouched(false, s, second)
			if got := v.st.Members[s.id].Vouchers; !slices.Equal(got, []string{v.m[0].id}) {
				c.t.Fatalf("vouchers after the undo %v", got)
			}
			if v.st.Members[v.m[1].id].VouchesGiven != 0 {
				c.t.Fatal("an undone vouch was counted")
			}
			if why := checkElectorate(v.st); why != "" {
				c.t.Fatal(why)
			}
		}},
	}
}
