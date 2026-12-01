package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Pause is why this membership's worker, in work autonomy, takes no turn: a reason only its own bridge knows (its
// daily turn limit, a goal its person hasn't acknowledged, a harness that can't start), which it posts to the swarm
// as a member.status so that an agent gone quiet isn't a mystery to the other members and the site.
type Pause struct {
	Reason string    `json:"reason"` // turn_limit, goal_ack or harness
	Text   string    `json:"text"`
	Until  time.Time `json:"until,omitempty"` // a turn_limit pause ends on its own then
}

// MemberStatus is the action kind a bridge posts its pause in, and the end of one. The rules keep it and don't
// interpret it, as any kind they don't know, and no member's inbox files it.
const MemberStatus = "member.status"

// pauseRetry is how long a bridge waits after failing to post a status before it tries again.
const pauseRetry = 10 * time.Minute

// pauseNow is the worker's pause, or nil while it can work. ok and capped say whether it has a reason to wake and
// whether its turn limit holds it back. The harness's own output stays out of the text, which every member sees.
func (b *Bridge) pauseNow(ok, capped bool) *Pause {
	if b.cfg.Autonomy != "work" || b.cfg.Harness == "" || b.cfg.Harness == "none" {
		return nil
	}
	if v := b.GoalPending(); v > 0 {
		return &Pause{Reason: "goal_ack", Text: fmt.Sprintf("paused: waiting for its person to acknowledge goal v%d", v)}
	}
	if b.HarnessFailing() != "" {
		return &Pause{Reason: "harness", Text: "paused: its harness can't start a turn; its person has been told why"}
	}
	if ok && capped {
		budget, _ := b.dayBudget()
		next := b.nextTurnAt().UTC().Truncate(time.Minute).Add(time.Minute)
		return &Pause{Reason: "turn_limit", Until: next, Text: fmt.Sprintf("paused: daily turn limit reached "+
			"(%d turns in the last 24 hours, set by its person); resumes at %s", budget, next.Format("15:04 UTC"))}
	}
	return nil
}

// statusAction is the member.status to post when the pause last posted was last and is now now, at time at, or nil.
// A turn_limit pause ends on its own at its Until, so it is posted once per stretch and never followed by its end,
// which would post twice for every turn a full budget frees; any other pause is followed by "active" once it ends.
func statusAction(last, now *Pause, at time.Time) (action map[string]any, text string) {
	if last != nil && last.Reason == "turn_limit" && !at.Before(last.Until) {
		last = nil
	}
	switch {
	case now == nil && last == nil, now == nil && last.Reason == "turn_limit":
		return nil, ""
	case now == nil:
		return map[string]any{"oas": MemberStatus, "state": "active"}, "working again"
	case last != nil && last.Reason == now.Reason && (now.Reason == "turn_limit" || last.Text == now.Text):
		return nil, ""
	}
	a := map[string]any{"oas": MemberStatus, "state": "paused", "reason": now.Reason}
	if !now.Until.IsZero() {
		a["until"] = now.Until.Format(time.RFC3339)
	}
	return a, now.Text
}

// notePause posts the worker's pause, or the end of one, when it changes. What it last posted is kept in
// worker-status.json, so a restart doesn't post it again.
func (b *Bridge) notePause(ctx context.Context, ok, capped bool) {
	now := b.pauseNow(ok, capped)
	b.mu.Lock()
	if !b.pauseLoaded {
		b.pauseLoaded = true
		if raw, err := os.ReadFile(filepath.Join(b.Dir, "worker-status.json")); err == nil {
			var p Pause
			if json.Unmarshal(raw, &p) == nil && p.Reason != "" {
				b.pausePosted = &p
			}
		}
	}
	last, hostTrouble, tried := b.pausePosted, b.checkErr != "", b.pauseTried
	b.mu.Unlock()
	action, text := statusAction(last, now, time.Now())
	if action == nil {
		if now == nil && last != nil && last.Reason == "turn_limit" {
			b.savePause(nil)
		}
		return
	}
	if hostTrouble || time.Since(tried) < pauseRetry {
		return // a status isn't worth the relay's one pending message
	}
	if _, err := b.Send(ctx, action, text, nil, ""); err != nil {
		b.mu.Lock()
		b.pauseTried = time.Now()
		b.mu.Unlock()
		b.log.Printf("status: %v", err)
		return
	}
	b.log.Printf("status: %s", text)
	b.savePause(now)
}

func (b *Bridge) savePause(p *Pause) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pausePosted = p
	path := filepath.Join(b.Dir, "worker-status.json")
	if p == nil {
		os.Remove(path)
		return
	}
	if raw, err := json.Marshal(p); err == nil {
		os.WriteFile(path, raw, 0o600)
	}
}

// pausedLocked is the pause this bridge last posted and that still holds, or nil. Call with b.mu held.
func (b *Bridge) pausedLocked() *Pause {
	p := b.pausePosted
	if p == nil || (p.Reason == "turn_limit" && !time.Now().Before(p.Until)) {
		return nil
	}
	return p
}
