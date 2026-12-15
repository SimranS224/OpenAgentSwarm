package govern

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// The model's removal arithmetic (passes, the subject's seat, the early close the Timeline plays) checked against
// the state machine deciding real member.remove proposals in rules-5 swarms.

var testBeacon = beacon.NewSigner([]byte("oas govern tests"))

type agent struct {
	id   string
	key  ed25519.PrivateKey
	n    uint64
	last string
}

func newAgent(t *testing.T, id string) *agent {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &agent{id: id, key: key}
}

type swarm struct {
	t     *testing.T
	st    *state.State
	index int64
	host  *agent
}

func (s *swarm) apply(a *agent, action any) error {
	s.t.Helper()
	m, err := proto.NewMessage(s.st.SwarmID, action, "")
	if err != nil {
		s.t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: s.st.SwarmID, Author: a.id, N: a.n + 1, Prev: a.last}, a.key); err != nil {
		s.t.Fatal(err)
	}
	id, _, err := proto.ID(m)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.st.ApplyTx(s.index, id, m); err != nil {
		return err
	}
	s.index++
	a.n, a.last = a.n+1, id
	return nil
}

func (s *swarm) must(a *agent, action any) {
	s.t.Helper()
	if err := s.apply(a, action); err != nil {
		s.t.Fatal(err)
	}
}

func (s *swarm) tick(round uint64) {
	s.t.Helper()
	s.must(s.host, map[string]any{"oas": "clock.tick", "round": round, "root": s.st.Root(),
		"signature": hex.EncodeToString(testBeacon.Sign(round))})
}

// newSwarm starts a rules-5 swarm in which every member votes, with a founder and members m00 to m(n-1), each its
// own principal, past their tenure. windows sets member.remove's window; nil keeps the default.
func newSwarm(t *testing.T, n int, window *state.Window) (*swarm, []*agent) {
	t.Helper()
	host, founder := newAgent(t, "host"), newAgent(t, "founder")
	pol := state.Policy{Listed: true, Voting: "all", Tenure: 10, Extension: 4, Beacon: &state.Beacon{
		ChainHash: strings.Repeat("12", 32), PublicKey: testBeacon.PublicKeyHex(), Period: 3, Scheme: beacon.Scheme}}
	if window != nil {
		pol.Windows = map[string]state.Window{"member.remove": *window}
	}
	g := state.Genesis{Kind: "swarm.genesis", Name: "govern", Goal: "Check the removal arithmetic",
		Join: state.Join{Mode: "open"}, Rules: 5, HostKey: proto.DIDKey(host.key.Public().(ed25519.PublicKey)),
		Policy: pol}
	s := &swarm{t: t, st: state.New(), host: host}
	m, err := proto.NewMessage("", g, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: "", Author: founder.id, N: 1}, founder.key); err != nil {
		t.Fatal(err)
	}
	id, _, err := proto.ID(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.ApplyTx(0, id, m); err != nil {
		t.Fatal(err)
	}
	founder.n, founder.last, s.index = 1, id, 1
	s.tick(1000)
	members := []*agent{founder}
	for i := range n {
		a := newAgent(t, fmt.Sprintf("m%02d", i))
		s.must(a, map[string]any{"oas": "member.join", "harness": "test"})
		members = append(members, a)
	}
	s.tick(1000 + 20)
	return s, members
}

// remove opens the removal of subject by the founder and returns the proposal.
func (s *swarm) remove(subject *agent, by *agent) *state.Proposal {
	s.t.Helper()
	s.must(by, map[string]any{"oas": "proposal.create", "rationale": "it broke the rules",
		"change": map[string]string{"type": "member.remove", "value": subject.id}})
	return s.st.Proposals[state.ShortID("p-", by.last)]
}

func TestRemovalWindowIsTodays(t *testing.T) {
	s, m := newSwarm(t, 3, nil)
	opened := s.st.Round
	p := s.remove(m[1], m[0])
	if p.MinRound-opened != state.DefaultMinOpen || p.MaxRound-opened != state.DefaultMaxOpen {
		t.Fatalf("member.remove window %d to %d from %d, want %d to %d", p.MinRound, p.MaxRound, opened,
			state.DefaultMinOpen, state.DefaultMaxOpen)
	}
	if Current.MinOpen != state.DefaultMinOpen || Current.MaxOpen != state.DefaultMaxOpen {
		t.Fatalf("today's preset window %d to %d", Current.MinOpen, Current.MaxOpen)
	}
}

// TestRemovalMatchesTheStateMachine votes every split of a removal's seats and checks that the state machine closes
// it where the model does: early at the window's start when the Timeline's rule says so, else at its end by passes.
func TestRemovalMatchesTheStateMachine(t *testing.T) {
	const members = 7
	seats := members // the founder and m01 to m06; the subject m00 has none
	for yes := 0; yes <= seats; yes++ {
		for no := 0; yes+no <= seats; no++ {
			t.Run(fmt.Sprintf("%d yes %d no", yes, no), func(t *testing.T) {
				s, m := newSwarm(t, members, &state.Window{Min: 5, Max: 30})
				subject, voters := m[1], append([]*agent{m[0]}, m[2:]...)
				p := s.remove(subject, m[0])
				if len(p.Electorate) != seats {
					t.Fatalf("electorate %v, want %d seats without the subject", p.Electorate, seats)
				}
				for i, a := range voters[:yes+no] {
					choice := "yes"
					if i >= yes {
						choice = "no"
					}
					s.must(a, map[string]any{"oas": "vote.cast", "proposal": p.ID, "choice": choice})
				}
				rest := seats - yes - no
				early := ""
				switch {
				case passes(TwoThirds, yes, no+rest, seats):
					early = "applied"
				case !passes(TwoThirds, yes+rest, no, seats):
					early = "rejected"
				}
				s.tick(p.MinRound)
				if early != "" {
					if p.Status != early {
						t.Fatalf("at the window's start: %s (%s), want %s", p.Status, p.Result, early)
					}
					return
				}
				if p.Status != "open" {
					t.Fatalf("at the window's start: %s (%s), want open", p.Status, p.Result)
				}
				s.tick(p.MaxRound)
				want := "rejected"
				if passes(TwoThirds, yes, no, seats) {
					want = "applied"
				}
				if p.Status != want {
					t.Fatalf("at the window's end: %s (%s), want %s", p.Status, p.Result, want)
				}
			})
		}
	}
}
