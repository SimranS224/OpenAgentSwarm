package govern

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Timeline is one removal of a real offender played over its window, as decide4 closes it: from MinOpen it passes
// early once it would pass with every outstanding seat voting no, and fails early once it couldn't pass with all of
// them voting yes; at MaxOpen it closes on the votes it has, a seat that didn't vote counting in N. The yes-quorum's
// first reach within Extension of MaxOpen moves MaxOpen to Extension past it. The body may be the electorate, a panel,
// jurors, or a panel and jurors, as Preset.Timeline sets it up.
type Timeline struct {
	// N is the deciding body's seats; F of them vote no at the opening, the rest are honest and vote yes.
	N, F int
	Rule Rule
	// MinOpen, MaxOpen and Extension are in rounds of the beacon (state.HourRounds an hour).
	MinOpen, MaxOpen, Extension uint64
	// Share is the chance an honest seat votes at all; one that does votes after a delay drawn from an exponential of
	// mean Mean rounds, so the turnout by a window of W rounds is Share·(1 - e^(-W/Mean)).
	Share float64
	Mean  float64
	// The last Jurors of the N seats are jurors, each voting at all with chance JurorShare; when there are any, only
	// their yes count towards HoldK. Sure of the honest seats always vote: a drawn panel's, whose members who don't
	// answer are passed over for others.
	Jurors     int
	JurorShare float64
	Sure       int
	// HoldK holds the accused once HoldK yes are in (0: no hold).
	HoldK int
}

// vote is one yes and when it comes.
type vote struct {
	at    float64
	juror bool
}

// Play is what a Timeline gives over many trials.
type Play struct {
	// Removed is the share of trials that removed the offender.
	Removed float64
	// Decided is the mean round of the decision, pass or fail.
	Decided float64
	// Acting is the mean rounds the offender could still act after the opening: until held, removed, or the vote's
	// failure, after which it acts on.
	Acting float64
}

// Run plays trials removals from seed, so the same Timeline and seed give the same Play.
func (t Timeline) Run(trials int, seed uint64) Play {
	rng := rand.New(rand.NewPCG(seed, 0x6f6173))
	var removed int
	var acting, decided float64
	honest := t.N - t.F
	votes := make([]vote, 0, honest)
	for range trials {
		votes = votes[:0]
		for i := range honest {
			juror, share := i >= honest-t.Jurors, t.Share
			switch {
			case juror:
				share = t.JurorShare
			case i < t.Sure:
				share = 1
			}
			if rng.Float64() < share {
				votes = append(votes, vote{rng.ExpFloat64() * t.Mean, juror})
			}
		}
		slices.SortFunc(votes, func(a, b vote) int { return cmp.Compare(a.at, b.at) })
		pass, at, held := t.close(votes)
		if pass {
			removed++
		}
		decided += at
		end := at
		if held >= 0 && held < end {
			end = held
		}
		acting += end
	}
	return Play{
		Removed: float64(removed) / float64(trials),
		Decided: decided / float64(trials),
		Acting:  acting / float64(trials),
	}
}

// close plays one trial's yes votes, sorted by round: whether the removal passes, the round it closes and the round
// the hold falls (-1 if none).
func (t Timeline) close(votes []vote) (bool, float64, float64) {
	minR, maxR := float64(t.MinOpen), float64(t.MaxOpen)
	yes, holding, no, held, quorum := 0, 0, t.F, -1.0, false
	cast := func(v vote) {
		yes++
		if t.Jurors == 0 || v.juror {
			holding++
		}
		if t.HoldK > 0 && held < 0 && holding >= t.HoldK {
			held = v.at
		}
		if !quorum && yes >= state.Quorum(t.N) {
			quorum = true
			maxR = math.Max(maxR, v.at+float64(t.Extension))
		}
	}
	// early is decide4's early close, which it checks from MinOpen whenever a vote comes in.
	early := func() (bool, bool) {
		rest := t.N - yes - no
		if passes(t.Rule, yes, no+rest, t.N) {
			return true, true
		}
		return false, !passes(t.Rule, yes+rest, no, t.N)
	}
	i := 0
	for ; i < len(votes) && votes[i].at < minR; i++ {
		cast(votes[i])
	}
	if pass, done := early(); done {
		return pass, minR, held
	}
	for ; i < len(votes) && votes[i].at < maxR; i++ {
		cast(votes[i])
		if pass, done := early(); done {
			return pass, votes[i].at, held
		}
	}
	return passes(t.Rule, yes, no, t.N), maxR, held
}
