package govern

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// The tables' key rows, pinned: a change to the model or to the rules it reads from internal/state that moves a
// capture line fails here, and the note's tables (docs/governance/capture.md) need printing again.

var todayLines = []struct {
	n                  int
	turnout            float64
	shield, purge, bad string
}{
	{10, 1, "5 (50%)", "6 (60%)", "6 (60%)"},
	{10, 0.7, "4 (40%)", "6 (60%)", "5 (50%)"},
	{10, 0.4, "1 (10%)", "5 (50%)", "4 (40%)"},
	{30, 1, "11 (37%)", "20 (67%)", "16 (53%)"},
	{30, 0.7, "9 (30%)", "17 (57%)", "13 (43%)"},
	{30, 0.4, "7 (23%)", "13 (43%)", "10 (33%)"},
	{100, 1, "35 (35%)", "66 (66%)", "51 (51%)"},
	{100, 0.7, "27 (27%)", "58 (58%)", "42 (42%)"},
	{100, 0.4, "18 (18%)", "44 (44%)", "30 (30%)"},
	{300, 1, "101 (34%)", "200 (67%)", "151 (50%)"},
	{300, 0.7, "79 (26%)", "175 (58%)", "125 (42%)"},
	{300, 0.4, "52 (17%)", "133 (44%)", "88 (29%)"},
}
var knobLines30 = map[string][5]string{
	"today":                    {"9 (30%)", "9 (30%)", "17 (57%)", "13 (43%)", "never"},
	"honest members catch 80%": {"5 (17%)", "5 (17%)", "15 (50%)", "10 (33%)", "never"},
	"without vouching, 10% more unvouched faction voters":       {"7 (23%)", "7 (23%)", "16 (53%)", "12 (40%)", "never"},
	"hold after 3 yes from the electorate":                      {"3 (10%)", "3 (10%)", "10 (33%)", "3 (10%)", "never"},
	"recusal of 3 parties":                                      {"11 (37%)", "11 (37%)", "16 (53%)", "13 (43%)", "never"},
	"panel of 5, majority":                                      {"13 (43%)", "24 (80%)", "12 (40%)", "13 (43%)", "never"},
	"panel of 5, majority, 10 filings":                          {"22 (73%)", "27 (90%)", "6 (20%)", "13 (43%)", "never"},
	"panel of 9, two-thirds":                                    {"10 (33%)", "17 (57%)", "16 (53%)", "13 (43%)", "never"},
	"panel of 9, two-thirds, 10 filings":                        {"16 (53%)", "21 (70%)", "10 (33%)", "13 (43%)", "never"},
	"panel of 5, majority, hold after 3 of its yes":             {"10 (33%)", "15 (50%)", "10 (33%)", "10 (33%)", "never"},
	"3 jurors, majority":                                        {"never", "never", "never", "13 (43%)", "never"},
	"3 jurors answering 40%":                                    {"1 (3%)", "1 (3%)", "never", "13 (43%)", "never"},
	"panel of 5 and 3 jurors, majority":                         {"17 (57%)", "28 (93%)", "25 (83%)", "13 (43%)", "never"},
	"retraction on 3 confirmations":                             {"9 (30%)", "9 (30%)", "17 (57%)", "20 (67%)", "3 (10%)"},
	"retraction on 3 confirmations, then the electorate's vote": {"9 (30%)", "9 (30%)", "17 (57%)", "13 (43%)", "17 (57%)"},
}
var presetLines = []struct {
	preset string
	n      int
	cells  [5]string
}{
	{"today", 10, [5]string{"4 (40%)", "4 (40%)", "6 (60%)", "5 (50%)", "never"}},
	{"today", 30, [5]string{"9 (30%)", "9 (30%)", "17 (57%)", "13 (43%)", "never"}},
	{"today", 100, [5]string{"27 (27%)", "27 (27%)", "58 (58%)", "42 (42%)", "never"}},
	{"small trusted", 10, [5]string{"never", "never", "never", "8 (80%)", "never"}},
	{"small trusted", 30, [5]string{"never", "never", "never", "28 (93%)", "never"}},
	{"small trusted", 100, [5]string{"never", "never", "never", "97 (97%)", "never"}},
	{"open public", 10, [5]string{"never", "never", "never", "6 (60%)", "never"}},
	{"open public", 30, [5]string{"never", "never", "never", "24 (80%)", "never"}},
	{"open public", 100, [5]string{"never", "never", "never", "93 (93%)", "never"}},
	{"research", 10, [5]string{"7 (70%)", "9 (90%)", "6 (60%)", "5 (50%)", "6 (60%)"}},
	{"research", 30, [5]string{"15 (50%)", "29 (97%)", "22 (73%)", "17 (57%)", "22 (73%)"}},
	{"research", 100, [5]string{"44 (44%)", "99 (99%)", "80 (80%)", "56 (56%)", "80 (80%)"}},
}

func TestTodayLines(t *testing.T) {
	for _, want := range todayLines {
		c := Today(want.n, want.turnout)
		got := [3]string{cell(c, Shield), cell(c, Purge), cell(c, BadWork)}
		if got != [3]string{want.shield, want.purge, want.bad} {
			t.Errorf("N %d, turnout %.0f%%: shield, purge, bad work %v, want %v", want.n, 100*want.turnout, got,
				[3]string{want.shield, want.purge, want.bad})
		}
		if b := cell(c, Bloc); b != want.shield {
			t.Errorf("N %d, turnout %.0f%%: bloc %s, want the shield's %s: the electorate decides every case alike",
				want.n, 100*want.turnout, b, want.shield)
		}
	}
}

func TestKnobLines(t *testing.T) {
	for _, k := range knobs() {
		want, ok := knobLines30[k.name]
		if !ok {
			t.Fatalf("no pinned row for %q", k.name)
		}
		c := Today(30, 0.7)
		k.set(&c)
		if got := [5]string(lines(c)); got != want {
			t.Errorf("%s: %v, want %v", k.name, got, want)
		}
	}
}

func TestPresetLines(t *testing.T) {
	byName := map[string]Preset{}
	for _, p := range Presets {
		byName[p.Name] = p
	}
	for _, want := range presetLines {
		if got := [5]string(lines(byName[want.preset].Config(want.n, 0.7))); got != want.cells {
			t.Errorf("%s at N %d: %v, want %v", want.preset, want.n, got, want.cells)
		}
	}
}

// scan is Line by trying every faction from one up.
func scan(c Config, o Outcome) (int, bool) {
	for f := 1; f <= c.N; f++ {
		c.F = f
		if Prob(c, o) >= 0.5 {
			return f, true
		}
	}
	return 0, false
}

// TestLineBisects checks Line's bisection against a scan over every knob, preset and assumption the tables use.
func TestLineBisects(t *testing.T) {
	if testing.Short() {
		t.Skip("scans every faction size")
	}
	var cs []Config
	for _, at := range []struct {
		n       int
		turnout []float64
	}{{10, turnouts}, {30, []float64{0.7}}} {
		n := at.n
		for _, tu := range at.turnout {
			for _, k := range knobs() {
				c := Today(n, tu)
				k.set(&c)
				cs = append(cs, c)
			}
			for _, p := range Presets {
				for _, s := range stresses() {
					c := p.Config(n, tu)
					s.set(&c)
					cs = append(cs, c)
				}
			}
		}
	}
	for _, c := range cs {
		for _, o := range Outcomes {
			f, ok := Line(c, o)
			g, gok := scan(c, o)
			if f != g || ok != gok {
				t.Errorf("%+v %s: bisected %d %v, scanned %d %v", c, o, f, ok, g, gok)
			}
		}
	}
}

// TestElectorateHoldIsAWeapon: a hold that the electorate's yes votes trigger lets the faction move first, holding
// every honest member with HoldK votes, after which no honest vote or review counts.
func TestElectorateHoldIsAWeapon(t *testing.T) {
	for _, n := range sizes {
		c := Today(n, 1)
		c.HoldK = 3
		if f, _ := Line(c, Shield); f != 3 {
			t.Errorf("N %d: shield line %d, want the hold's 3", n, f)
		}
		if f, _ := Line(c, BadWork); f != 3 {
			t.Errorf("N %d: bad work line %d, want the hold's 3", n, f)
		}
		// With every honest vote void, a purge needs only a third of the seats to say yes, and the quorum.
		if f, want := lineOf(c, Purge), max(3, (n-1+2)/3, state.Quorum(n-1)); f != want {
			t.Errorf("N %d: purge line %d, want %d", n, f, want)
		}
	}
}

func lineOf(c Config, o Outcome) int {
	f, _ := Line(c, o)
	return f
}

// TestJurorsAreNotCaptured: jurors who answer and judge rightly decide every removal rightly, whatever the faction.
func TestJurorsAreNotCaptured(t *testing.T) {
	for _, n := range sizes {
		for _, p := range []Preset{SmallTrusted, OpenPublic} {
			c := p.Config(n, 0.4)
			c.JurorTurnout = 1
			for _, o := range []Outcome{Shield, Bloc, Purge, RetractGood} {
				if f, ok := Line(c, o); ok {
					t.Errorf("%s at N %d: %s line %d", p.Name, n, o, f)
				}
			}
		}
	}
}

// TestPanelMatchesThePaper: a drawn panel of five deciding by majority is captured as arXiv 2612.07908's peer juries
// were, about 10%, 50% and 90% of the time by a quarter, a half and three quarters of the seats.
func TestPanelMatchesThePaper(t *testing.T) {
	for _, tc := range []struct{ share, want float64 }{{0.25, 0.1035}, {0.5, 0.5}, {0.75, 0.8965}} {
		c := Config{N: 1000, F: int(tc.share * 1000), Vouching: true, Turnout: 1, Catch: 1, Adjudicator: Panel,
			PanelSize: 5, Rule: Majority}
		if got := Prob(c, Purge); math.Abs(got-tc.want) > 0.005 {
			t.Errorf("faction share %.2f: panel removes an honest member %.4f, want about %.4f", tc.share, got, tc.want)
		}
	}
}

// TestCasesMatchASimulation checks the exact case arithmetic against a seeded simulation of the same voters.
func TestCasesMatchASimulation(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	const trials = 40000
	for _, c := range []Config{
		{N: 30, F: 8, Vouching: true, Turnout: 0.7, Catch: 0.8, Adjudicator: Electorate, Rule: TwoThirds},
		{N: 30, F: 12, Vouching: true, Turnout: 0.7, Catch: 0.8, Adjudicator: Panel, PanelSize: 5, Rule: Majority},
		{N: 30, F: 12, Vouching: true, Turnout: 0.7, Catch: 0.9, Adjudicator: PanelAndJurors, PanelSize: 5, Jurors: 3,
			JurorTurnout: 0.8, Rule: Majority},
	} {
		for _, s := range []side{factionSide, honestSide} {
			want := c.removes(s, false)
			hits := 0
			for range trials {
				if simulateCase(rng, c, s) {
					hits++
				}
			}
			got := float64(hits) / trials
			if sd := math.Sqrt(want * (1 - want) / trials); math.Abs(got-want) > 4*sd+1e-3 {
				t.Errorf("%s, subject of side %d: simulated %.4f, exact %.4f", c.Adjudicator, s, got, want)
			}
		}
	}
}

// simulateCase plays one case about a member of side s, with no hold: the faction always votes against the right
// outcome, honest members vote with chance Turnout and rightly with chance Catch, a panel is drawn from those who
// answer and jurors vote as honest members do with chance JurorTurnout.
func simulateCase(rng *rand.Rand, c Config, s side) bool {
	fs, hs := c.seats(s)
	type voter struct{ faction, right bool }
	var answer []voter
	for range fs {
		answer = append(answer, voter{faction: true})
	}
	for range hs {
		if rng.Float64() < c.Turnout {
			answer = append(answer, voter{right: rng.Float64() < c.Catch})
		}
	}
	body := answer
	n := fs + hs
	if c.Adjudicator != Electorate {
		rng.Shuffle(len(answer), func(i, j int) { answer[i], answer[j] = answer[j], answer[i] })
		body = answer[:min(c.PanelSize, len(answer))]
		n = c.PanelSize + c.Jurors
		for range c.Jurors {
			if rng.Float64() < c.JurorTurnout {
				body = append(body, voter{right: rng.Float64() < c.Catch})
			}
		}
	}
	yes, no := 0, 0
	for _, v := range body {
		// Rightly is yes against the faction's member, no against an honest one; the faction votes the other way.
		removeVote := v.right && !v.faction
		if s == honestSide {
			removeVote = !removeVote
		}
		if removeVote {
			yes++
		} else {
			no++
		}
	}
	return passes(c.Rule, yes, no, n)
}

// TestReviewByHand: with one faction and one honest candidate besides the worker's principal, the faction accepts when
// it is drawn first and the honest one sends the work back when it is, with no one left to audit either verdict.
func TestReviewByHand(t *testing.T) {
	c := Config{ReviewTurnout: 1, Catch: 1}
	if got := c.reviewAccept(1, 1); math.Abs(got-0.5) > 1e-12 {
		t.Fatalf("accept %v, want 0.5", got)
	}
	if got := c.reviewAccept(0, 5); got != 0 {
		t.Fatalf("honest reviewers only: accept %v, want 0", got)
	}
	if got := c.reviewAccept(5, 0); math.Abs(got-1) > 1e-12 {
		t.Fatalf("faction reviewers only: accept %v, want 1", got)
	}
}

// TestRetractionWithoutAVoteIsAWeapon: when k confirmations retract on their own, k members of the faction retract
// any good work; sending the confirmed challenge to the jurors takes the weapon away.
func TestRetractionWithoutAVoteIsAWeapon(t *testing.T) {
	c := Today(100, 0.7)
	c.RetractK = 4
	if f := lineOf(c, RetractGood); f != 4 {
		t.Fatalf("retract good line %d, want 4", f)
	}
	c.Adjudicator, c.Jurors, c.JurorTurnout, c.Rule, c.RetractVote = Jurors, 5, 1, Majority, true
	if f, ok := Line(c, RetractGood); ok {
		t.Fatalf("retract good line %d with the jurors deciding", f)
	}
}

func TestTimelineIsSeeded(t *testing.T) {
	tl := Current.Timeline(30, 0.7, float64(state.HourRounds))
	if a, b := tl.Run(500, 3), tl.Run(500, 3); a != b {
		t.Fatalf("same seed, different plays: %+v and %+v", a, b)
	}
}

// TestTimelineKeepsTodaysOffenderActing: today an offender is removed early only once two-thirds of the seats have
// said yes, so at 40% turnout it acts to the window's end; a hold after three yes stops it within the hour.
func TestTimelineKeepsTodaysOffenderActing(t *testing.T) {
	h := float64(state.HourRounds)
	full := Current.Timeline(30, 1, h).Run(2000, 1)
	if full.Removed < 0.99 || full.Acting > 2*h {
		t.Errorf("full turnout: %+v", full)
	}
	low := Current.Timeline(30, 0.4, h).Run(2000, 1)
	if low.Acting < float64(state.DefaultMaxOpen)*0.99 {
		t.Errorf("40%% turnout: acting %.1f h, want the window's %d h", low.Acting/h, state.DefaultMaxOpen/state.HourRounds)
	}
	held := Current
	held.HoldK = 3
	if p := held.Timeline(30, 0.4, h).Run(2000, 1); p.Acting > h || p.Removed != low.Removed {
		t.Errorf("40%% turnout with a hold: %+v, removed without %.3f", p, low.Removed)
	}
	for _, p := range []Preset{SmallTrusted, OpenPublic} {
		if pl := p.Timeline(30, 0.4, h).Run(2000, 1); pl.Removed < 0.95 || pl.Acting > h {
			t.Errorf("%s at 40%% turnout: %+v", p.Name, pl)
		}
	}
}
