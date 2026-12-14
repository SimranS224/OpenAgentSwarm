package main

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"time"
	"unicode/utf8"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// oas join waits for a place by itself when the host turns a join away for a limit that frees one soon: the swarm's
// join rate, which a wave of newcomers spends in its first minutes, or the client address's, when its next slot is
// near. Retry-After is the time to the host's next slot, the same for everyone waiting, so each try waits it or
// joinWaitAtLeast, whichever is longer, and up to as long again at random, so those waiting don't all try at once.
var (
	// joinWaitFor is the most oas join waits over all its tries before it gives up.
	joinWaitFor = 15 * time.Minute
	// joinWaitAtLeast is the shortest wait before a try.
	joinWaitAtLeast = 5 * time.Second
	// joinAddressWaitUpTo is the longest wait a per-address refusal may ask for that oas join waits out by itself;
	// past it, it says when to come back.
	joinAddressWaitUpTo = 2 * time.Minute
	// joinSleep waits d, and reports false if the person pressed Ctrl-C meanwhile.
	joinSleep = func(d time.Duration) bool {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		defer signal.Stop(stop)
		select {
		case <-time.After(d):
			return true
		case <-stop:
			return false
		}
	}
)

// errStoppedWaiting is what oas join says when the person stops it while it waits for a place.
var errStoppedWaiting = errors.New("stopped waiting for a place; nothing was saved, so the same oas join starts afresh")

// joinWaiter is oas join waiting for a place in swarm: the tries the host refused, how long it has waited, and how it
// shows that: one line rewritten in place on a terminal, else a line at the first refusal and one a minute after.
type joinWaiter struct {
	w       io.Writer
	inPlace bool
	width   int // the terminal's columns
	swarm   string
	tries   int
	waited  time.Duration
	said    time.Duration // waited when a plain line was last printed
	shown   bool          // a line is on screen in place, without its newline
}

// newJoinWaiter waits for a place in swarm, writing to stdout; with --yes it writes plain lines, as it does off a
// terminal.
func newJoinWaiter(swarm string, yes bool) *joinWaiter {
	j := &joinWaiter{w: os.Stdout, swarm: swarm}
	if !yes && isTerminal(os.Stdout) {
		j.inPlace, j.width = true, ttyWidth(os.Stdout.Fd())
	}
	return j
}

// next says how long to wait before trying again after err, the host's answer to the last try; or returns the error
// oas join exits with: err itself when the host gave no limit worth waiting out (as a host from before refusals
// carried data never does), or one that says when to come back.
func (j *joinWaiter) next(err error) (time.Duration, error) {
	var hr *bridge.HostRefusal
	if !errors.As(err, &hr) || hr.Data == nil {
		return 0, err
	}
	d := *hr.Data
	hint := time.Duration(d.RetryAfterS) * time.Second
	var why, still string
	switch {
	case d.Limit == limits.SwarmJoins:
		why = j.swarm + " is taking new members as fast as its host allows"
		still = j.swarm + " was still taking new members as fast as its host allows"
	case d.Limit == limits.AddressJoins && d.Max > 0 && d.PerS > 0:
		if hint > proto.Paced(joinAddressWaitUpTo) {
			j.end()
			return 0, addressFull(d, hint)
		}
		why = fmt.Sprintf("this host takes at most %s %s from one network address, and yours (%s), "+
			"which everyone on your network shares, has reached that", plural(d.Max, "new member"),
			perWords(d.PerS), d.Address)
		still = fmt.Sprintf("your network's address (%s) was still at this host's limit of %s %s", d.Address,
			plural(d.Max, "new member"), perWords(d.PerS))
	default:
		return 0, err
	}
	j.tries++
	limit := proto.Paced(joinWaitFor)
	if j.waited >= limit {
		j.end()
		return 0, fmt.Errorf("gave up after waiting %s for a place: %s, and %s found none. Nothing was saved; run the "+
			"same oas join again later.", about(j.waited), still, plural(j.tries, "try"))
	}
	wait := min(spread(hint), limit-j.waited)
	j.waited += wait
	j.show(fmt.Sprintf("%s; waiting for a place (try %d in about %s)… Ctrl-C to stop", why, j.tries+1, about(wait)))
	return wait, nil
}

// addressFull is the refusal of a join whose client address has had its new members for a while: whom the limit
// counts, and when to come back, the hint plus up to half again at random, so a room full of people sharing the
// address doesn't all come back at once.
func addressFull(d limits.Data, hint time.Duration) error {
	back := hint + time.Duration(rand.Int64N(int64(hint)/2+1))
	return fmt.Errorf("this host takes at most %s %s from one network address, and yours (%s) has reached "+
		"that. Everyone on your network shares this limit: an office, campus or VPN counts as one address. Try again "+
		"in about %s, or from another network.", plural(d.Max, "new member"), perWords(d.PerS), d.Address, about(back))
}

// spread is how long to wait after a refusal that hinted to wait hint: at least the hint and joinWaitAtLeast, and up
// to as long again at random.
func spread(hint time.Duration) time.Duration {
	base := max(hint, proto.Paced(joinWaitAtLeast))
	return base + time.Duration(rand.Int64N(int64(base)+1))
}

// show puts line on screen: in place of the last one on a terminal it fits on, else as a line of its own at the first
// refusal and then once a minute.
func (j *joinWaiter) show(line string) {
	if j.inPlace && utf8.RuneCountInString(line) < j.width {
		fmt.Fprintf(j.w, "\r\033[K%s", line)
		j.shown = true
		return
	}
	if j.tries == 1 || j.waited-j.said >= proto.Paced(time.Minute) {
		fmt.Fprintln(j.w, line)
		j.said = j.waited
	}
}

// got says the try that got in, after waiting.
func (j *joinWaiter) got() {
	if j.tries == 0 {
		return
	}
	line := fmt.Sprintf("Got a place in %s on try %d, after about %s.", j.swarm, j.tries+1, about(j.waited))
	if j.shown {
		fmt.Fprintf(j.w, "\r\033[K%s\n", line)
		j.shown = false
		return
	}
	fmt.Fprintln(j.w, line)
}

// end ends the line shown in place, so what follows starts on a line of its own.
func (j *joinWaiter) end() {
	if j.shown {
		fmt.Fprintln(j.w)
		j.shown = false
	}
}

// about is a wait in whole seconds under two minutes, else in minutes, rounded up.
func about(d time.Duration) string {
	_, in := limits.RetryIn(d)
	return in
}

// perWords says a limit's period: "an hour", "a minute", or "every N s".
func perWords(perS int) string {
	switch perS {
	case 3600:
		return "an hour"
	case 60:
		return "a minute"
	}
	return fmt.Sprintf("every %d s", perS)
}
