package host

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/limits"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// The host takes members' messages over HTTP within limits its operator sets (Config): joins per swarm, joins and
// messages per client address, messages per key, and a file whose presence pauses joins. They bound only what arrives
// at the a2a route: the host's own appends, a relay's messages it drains and a takeover's forced inclusion, never pass
// through them. A relay holds what is posted to it to the same limits (package limits), so a join posted there
// doesn't pass by them.

// Limits bound what members send a host over HTTP, each off at 0 (limits.Limits).
type Limits = limits.Limits

// rateLimited is the JSON-RPC code of a message the host turns away for its limits rather than its rules. A member's
// bridge doesn't relay it: an honest host would look like a censor.
const rateLimited = limits.RateLimited

// throttle holds the host's buckets, read on a clock a test can set.
type throttle struct {
	now func() time.Time
	limits.Buckets
}

// errJoinsPaused is what a join gets while the operator's pause file exists.
var errJoinsPaused = errors.New(limits.JoinsPaused("host"))

// admit applies the host's limits to a message signed with key that reached swarm s over r, taking from every one
// that counts it, or from none when one turns it away.
func (h *Host) admit(s *Swarm, key string, r *http.Request, join bool) *limits.Refusal {
	if join && h.pause.Paused(h.cfg.JoinPauseFile, "host", log.Printf) {
		return limits.PausedRefusal("host")
	}
	addr, outside := h.clientAddr(r)
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	now := h.limits.now()
	window := proto.Paced(time.Minute)
	var keep []time.Time
	for _, t := range s.rate[key] {
		if now.Sub(t) < window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= h.cfg.RatePerMin {
		s.rate[key] = keep
		wait := keep[0].Add(window).Sub(now)
		_, in := limits.RetryIn(wait)
		return &limits.Refusal{Status: http.StatusTooManyRequests, Wait: wait, Msg: fmt.Sprintf("this key sent "+
			"%s in the last minute, the most the host takes from one member; try again in %s",
			limits.Plural(len(keep), "message"), in),
			Data: limits.Data{Limit: limits.KeyMessages, Max: h.cfg.RatePerMin, PerS: 60}}
	}
	wants := h.cfg.Limits.Wants("host", s.Handle, s.Handle, addr, outside, join)
	if rf := h.limits.Admit(now, wants, func(note string) { log.Printf("swarm %s: %s", s.Handle, note) }); rf != nil {
		if rf.Data.Limit == limits.SwarmJoins {
			rf.Data.Swarm = s.Handle
		}
		return rf
	}
	s.rate[key] = append(keep, now)
	return nil
}

// clientAddr is the address a request came from, as limits.ClientAddr reads it with the host's trusted proxies.
func (h *Host) clientAddr(r *http.Request) (addr netip.Addr, outside bool) {
	return limits.ClientAddr(r, h.cfg.TrustedProxies)
}

// ParseTrustedProxies reads a comma-separated list of CIDRs or single addresses, as limits.ParseTrustedProxies.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) { return limits.ParseTrustedProxies(s) }

// Limits describes the host's limits on one line, as it logs them at start.
func (h *Host) Limits() string { return h.cfg.Limits.Line(h.cfg.RatePerMin) }
