package bridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"runtime"
	"sync"
)

// gateStuck is why a sandboxed run's processes outlived every sweep (sweepRun), after which the gate stays held for
// good: no program holding a secret starts, and no check runs, until the bridge restarts.
type gateStuck struct{ why string }

func (e gateStuck) Error() string {
	return "a sandboxed run's processes outlived every attempt to end them (" + e.why + "), so this bridge starts no " +
		"check, push or signed-in turn until it restarts: run oas stop, then oas start"
}

// secretGateOn is whether a sandboxed run and a program holding a secret keep apart (secretGate): on macOS, where a
// check reads any other process's starting environment that isn't Apple's or hardened (KERN_PROCARGS2), which no
// Seatbelt rule closes. On Linux a check's pid namespace shows it no process but its own.
var secretGateOn = runtime.GOOS == "darwin"

// secrets keeps a sandboxed run (a check, a prepare step or a challenge's re-run) and a program the bridge starts with
// a secret in its environment (a push with a forge's token, a headless turn whose harness signs in without the model
// proxy) from running at once, so no check reads that secret where it runs. A run counts from its start until the
// bridge's last look for what it left (sweepCheck); either side waits for the other to be done, and when both wait
// they take turns.
var secrets secretGate

// secretGate admits runs or holders, never both. Each side may have several at once; one waiting keeps the other from
// coming in again, so neither waits for good, except that a holder comes in beside a holder already in (a push the
// agent makes during a signed-in turn), as a holder that waited behind a run waiting for the turn would wait for good.
type secretGate struct {
	mu      sync.Mutex
	active  [2]int
	waiting [2]int
	next    int           // 1 + the side that comes in next while both want to, or 0
	changed chan struct{} // closed and replaced whenever the gate changes
	stuck   string        // why a run's processes outlived every sweep, after which nothing comes in (stick)
}

const (
	gateRun  = 0 // a sandboxed run
	gateHold = 1 // a program holding a secret
)

// enter waits until side may come in, or ctx is done, and returns the function that lets it out, called once.
func (g *secretGate) enter(ctx context.Context, side int) (func(), error) {
	if !secretGateOn {
		return func() {}, nil
	}
	other := 1 - side
	g.mu.Lock()
	if g.stuck != "" {
		defer g.mu.Unlock()
		return nil, gateStuck{g.stuck}
	}
	g.waiting[side]++
	if g.active[other] > 0 {
		g.next = 1 + side
	}
	// A holder comes in beside one already in though a run waits for its turn: a push the agent makes during a
	// signed-in turn would otherwise wait behind a run that waits for the turn.
	blocked := func() bool {
		joins := side == gateHold && g.active[side] > 0
		return g.active[other] > 0 || (g.waiting[other] > 0 && g.next == 1+other && !joins)
	}
	for blocked() {
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		ch := g.changed
		g.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			g.mu.Lock()
			g.waiting[side]--
			if g.waiting[side] == 0 && g.next == 1+side {
				g.next = 0
			}
			g.notifyLocked()
			g.mu.Unlock()
			return nil, ctx.Err()
		}
		g.mu.Lock()
		if g.stuck != "" {
			g.waiting[side]--
			g.mu.Unlock()
			return nil, gateStuck{g.stuck}
		}
	}
	g.waiting[side]--
	g.active[side]++
	if g.waiting[other] > 0 {
		g.next = 1 + other
	} else if g.next == 1+side {
		g.next = 0
	}
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.active[side]--
			if g.active[side] == 0 && g.waiting[other] > 0 {
				g.next = 1 + other
			}
			g.notifyLocked()
			g.mu.Unlock()
		})
	}, nil
}

// stick keeps the gate held by the run that couldn't end its processes, for good, and turns every waiter and later
// comer away: what the run left may read a secret's holder's environment, and may yet start more.
func (g *secretGate) stick(why string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stuck == "" {
		g.stuck = why
	}
	g.notifyLocked()
}

// stuckWhy is why the gate is held for good, or "".
func (g *secretGate) stuckWhy() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stuck
}

// held reports whether a program holding a secret runs now, so that no sandboxed run can.
func (g *secretGate) held() bool {
	if !secretGateOn {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active[gateHold] > 0
}

// running reports whether a sandboxed run is alive now, so that no program holding a secret can start.
func (g *secretGate) running() bool {
	if !secretGateOn {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active[gateRun] > 0
}

func (g *secretGate) notifyLocked() {
	if g.changed != nil {
		close(g.changed)
		g.changed = nil
	}
}

// holdMark is a variable, its value random, that a program holding a secret starts with, so endMarked finds whatever
// it leaves running with its environment once it ends, before a sandboxed run may start.
func holdMark() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "OAS_HOLDS_SECRET=" + hex.EncodeToString(b)
}

// sandboxAlarmLocked raises SANDBOX once the secret gate is held for good (gateStuck), which lasts until the bridge
// restarts. Call with b.mu held.
func (b *Bridge) sandboxAlarmLocked() {
	if why := secrets.stuckWhy(); why != "" {
		if _, raised := b.alarmKeys["sandbox"]; !raised {
			b.alarmFor("sandbox", "SANDBOX: "+gateStuck{why}.Error())
		}
	}
}
