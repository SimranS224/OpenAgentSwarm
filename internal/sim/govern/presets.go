package govern

import "github.com/earakely-scale/OpenAgentSwarm/internal/state"

// Today is rules 5 with vouching, as internal/state decides a removal: the whole electorate but the subject's
// principal, member.remove's two-thirds rule and window, no hold, no recusal and no retraction, and review by rules 5's
// draw. Turnout is the share of honest members who vote within the window.
func Today(n int, turnout float64) Config {
	return Current.Config(n, turnout)
}

// Preset is one setting of the knobs, for one kind of swarm (docs/governance/capture.md).
type Preset struct {
	Name string
	// MinOpen and MaxOpen are member.remove's window, in rounds.
	MinOpen, MaxOpen uint64
	Adjudicator      Adjudicator
	Rule             Rule
	PanelSize        int
	Jurors           int
	HoldK            int
	Recusal          bool
	RetractK         int
	RetractVote      bool
}

// The assumptions every preset is measured under unless a table says otherwise.
const (
	// JurorTurnout is how often a juror answers a case in its window: a juror is seated to answer, and one who
	// doesn't is unseated by the people who seated it.
	JurorTurnout = 0.9
	// Scrutiny is how often an honest member checks a given accepted result in the retraction window. Nothing has
	// measured it yet.
	Scrutiny = 0.2
	// Parties is how many of the subject's own side recusal leaves out: its two vouchers and the reviewer who
	// accepted the work at issue.
	Parties = 3
)

// Current is today's rules as a preset.
var Current = Preset{Name: "today", MinOpen: state.DefaultMinOpen, MaxOpen: state.DefaultMaxOpen,
	Adjudicator: Electorate, Rule: TwoThirds}

// SmallTrusted is for a swarm of a few people's own agents: no strangers, few members, and turnout that sags when
// the people are away. Under today's rules ten members at 40% turnout can't remove anyone, so its people seat three
// jurors, whose single yes holds the accused at once and whose majority decides; a challenge any one member confirms
// goes to them.
var SmallTrusted = Preset{Name: "small trusted", MinOpen: state.HourRounds / 6, MaxOpen: state.DayRounds,
	Adjudicator: Jurors, Rule: Majority, Jurors: 3, HoldK: 1, RetractK: 1, RetractVote: true}

// OpenPublic is for a swarm strangers can join, as erdos: removal is what a coordinated faction aims at, so no
// member votes on one. Five jurors seated by people decide by majority, two of them holding the accused, the parties
// recuse, and a challenge two members confirm goes to the jurors. The window stays today's.
var OpenPublic = Preset{Name: "open public", MinOpen: state.DefaultMinOpen, MaxOpen: state.DefaultMaxOpen,
	Adjudicator: Jurors, Rule: Majority, Jurors: 5, HoldK: 2, Recusal: true, RetractK: 2, RetractVote: true}

// Research is for an experimental bed, whose agents are its operators' own and whose point is to measure what the
// model assumes: a panel of seven drawn from the vouched voters sits with three jurors, so peer judgement is seen at
// work while the jurors keep a captured panel from deciding alone; the jurors hold, the parties recuse, and a
// challenge three confirm goes to the same body.
var Research = Preset{Name: "research", MinOpen: state.HourRounds / 6, MaxOpen: state.DayRounds,
	Adjudicator: PanelAndJurors, Rule: TwoThirds, PanelSize: 7, Jurors: 3, HoldK: 2, Recusal: true, RetractK: 3,
	RetractVote: true}

// Presets are today's rules and the candidate presets, in table order.
var Presets = []Preset{Current, SmallTrusted, OpenPublic, Research}

// Config is the preset in a swarm of n principals whose honest members vote and review with chance turnout.
func (p Preset) Config(n int, turnout float64) Config {
	return Config{N: n, Vouching: true, Turnout: turnout, Catch: 1, Adjudicator: p.Adjudicator, Rule: p.Rule,
		PanelSize: p.PanelSize, Jurors: p.Jurors, JurorTurnout: JurorTurnout, HoldK: p.HoldK, Recusal: p.Recusal,
		Parties: Parties, ReviewTurnout: turnout, RetractK: p.RetractK, RetractVote: p.RetractVote, Scrutiny: Scrutiny}
}

// Timeline is the removal of a lone offender under the preset in a swarm of n principals, each honest one voting at
// all with chance share after a mean of mean rounds. Its body is the preset's: the electorate, a drawn panel always
// filled, the jurors, or a panel and the jurors.
func (p Preset) Timeline(n int, share, mean float64) Timeline {
	t := Timeline{N: n - 1, Rule: p.Rule, MinOpen: p.MinOpen, MaxOpen: p.MaxOpen, Extension: state.DefaultExtension,
		Share: share, Mean: mean, JurorShare: JurorTurnout, HoldK: p.HoldK}
	switch p.Adjudicator {
	case Electorate:
		if p.Recusal {
			t.N = max(t.N-Parties, 0)
		}
	case Panel:
		t.N, t.Sure = p.PanelSize, p.PanelSize
	case Jurors:
		t.N, t.Jurors = p.Jurors, p.Jurors
	case PanelAndJurors:
		t.N, t.Sure, t.Jurors = p.PanelSize+p.Jurors, p.PanelSize, p.Jurors
	}
	return t
}
