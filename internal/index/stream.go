package index

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// DefaultMaxStreams bounds the event streams an index serves at once, across every swarm; past it a client is told
// to come back later and polls /activity meanwhile.
const DefaultMaxStreams = 500

// StreamReplay is how many of the events a reconnecting client missed a stream sends it again, at most.
const StreamReplay = 200

// streamBuffer is how many events a stream holds for a slow client before giving it up: the client reconnects and is
// sent what it missed.
const streamBuffer = 256

var (
	// streamWrite bounds one write to a stream, in place of the server's write timeout, which a stream would outlive.
	streamWrite = 30 * time.Second
	// pumpGap is the least time between two scans of a swarm's new entries, so a burst is read in one.
	pumpGap = 100 * time.Millisecond
)

// StreamHello is a stream's first event: how many entries the index has read of the swarm's log, the newest event's
// index (-1 before the first), how many events follow at once as a replay of those the client missed, and whether
// some it missed were left out, in which case it should read the swarm afresh.
type StreamHello struct {
	Size   int64 `json:"size"`
	Latest int64 `json:"latest"`
	Replay int   `json:"replay"`
	Gap    bool  `json:"gap,omitempty"`
}

type listener struct{ ch chan Event }

// publish hands e to every stream of the swarm. A stream whose client is too far behind is closed rather than waited
// for, since scan runs under the index's lock. Call with x.mu held.
func (t *tracked) publish(e Event) {
	for l := range t.subs {
		select {
		case l.ch <- e:
		default:
			close(l.ch)
			delete(t.subs, l)
		}
	}
}

// pump turns the entries the swarm's bridge replays into events as they arrive, so streams hear of them at once rather
// than at the next read of the swarm.
func (x *Index) pump(ctx context.Context, t *tracked) {
	for {
		ch := t.b.Changes()
		x.mu.Lock()
		t.scan()
		x.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ch:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pumpGap):
		}
	}
}

// since is the events after index after, the newest n of them at most, and whether any after it are left out: past
// n, or already dropped from the buffer (every event before droppedTo was).
func since(events []Event, droppedTo, after int64, n int) ([]Event, bool) {
	i := sort.Search(len(events), func(i int) bool { return events[i].Index > after })
	out := events[i:]
	gap := droppedTo > after+1
	if len(out) > n {
		out, gap = out[len(out)-n:], true
	}
	return append([]Event(nil), out...), gap
}

// lastSeen is the index of the last event a client saw: its Last-Event-ID, which an EventSource sends when it
// reconnects, else its after parameter, else -1.
func lastSeen(r *http.Request) int64 {
	for _, v := range []string{r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after")} {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	return -1
}

func entryFrame(e Event) []byte {
	data, _ := json.Marshal(e)
	return fmt.Appendf(nil, "id: %d\nevent: entry\ndata: %s\n\n", e.Index, data)
}

// serveStream is GET /v1/swarms/{id}/stream: server-sent events, a hello with the log's size, then each event the
// index reads from the swarm's log as it does, with the event's log index as its id and the JSON /activity gives.
func (x *Index) serveStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	limit := x.MaxStreams
	if limit <= 0 {
		limit = DefaultMaxStreams
	}
	if x.streams.Add(1) > int64(limit) {
		x.streams.Add(-1)
		w.Header().Set("Retry-After", "30")
		http.Error(w, "this index is serving as many streams as it can; read /activity instead", http.StatusServiceUnavailable)
		return
	}
	defer x.streams.Add(-1)
	after := lastSeen(r)

	x.mu.Lock()
	t := x.swarms[r.PathValue("id")]
	if t == nil || t.b == nil {
		x.mu.Unlock()
		http.Error(w, "no such swarm in this index", http.StatusNotFound)
		return
	}
	t.scan()
	hello := StreamHello{Size: t.scanned, Latest: -1}
	if n := len(t.events); n > 0 {
		hello.Latest = t.events[n-1].Index
	}
	var replay []Event
	if after >= 0 {
		replay, hello.Gap = since(t.events, t.droppedTo, after, StreamReplay)
	}
	hello.Replay = len(replay)
	l := &listener{ch: make(chan Event, streamBuffer)}
	if t.subs == nil {
		t.subs = map[*listener]struct{}{}
	}
	t.subs[l] = struct{}{}
	done := t.done
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		delete(t.subs, l)
		x.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	send := func(b []byte) bool {
		rc.SetWriteDeadline(time.Now().Add(streamWrite)) // not every writer supports deadlines; those that don't have none
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	// The hello's id is where the client stands once it has read the replay's start: a reconnect then asks for no more
	// than it lacks.
	id := hello.Latest
	if after >= 0 {
		id = after
	}
	data, _ := json.Marshal(hello)
	frame := fmt.Appendf(nil, "retry: 2000\n")
	if id >= 0 {
		frame = fmt.Appendf(frame, "id: %d\n", id)
	}
	frame = fmt.Appendf(frame, "event: hello\ndata: %s\n\n", data)
	for _, e := range replay {
		frame = append(frame, entryFrame(e)...)
	}
	if !send(frame) {
		return
	}
	every := x.StreamPing
	if every <= 0 {
		every = 15 * time.Second
	}
	ping := time.NewTicker(every)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-ping.C:
			if !send([]byte(": ping\n\n")) {
				return
			}
		case e, ok := <-l.ch:
			if !ok {
				return
			}
			frame := entryFrame(e)
			for more := true; more; {
				select {
				case e, ok := <-l.ch:
					if !ok {
						return
					}
					frame = append(frame, entryFrame(e)...)
				default:
					more = false
				}
			}
			if !send(frame) {
				return
			}
		}
	}
}
