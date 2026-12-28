package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/index"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

type sseFrame struct {
	id, event, data string
	at              time.Time
}

// openStream connects to a swarm's event stream and hands its frames, comments included, to the returned channel
// until the stream ends.
func openStream(t *testing.T, ctx context.Context, url, lastID string) (*http.Response, <-chan sseFrame) {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan sseFrame, 512)
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		close(out)
		return resp, out
	}
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		var f sseFrame
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if f.event != "" {
					f.at = time.Now()
					out <- f
				}
				f = sseFrame{}
			case strings.HasPrefix(line, ":"):
				out <- sseFrame{event: "comment", data: strings.TrimSpace(line[1:]), at: time.Now()}
			case strings.HasPrefix(line, "id: "):
				f.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				f.event = line[7:]
			case strings.HasPrefix(line, "data: "):
				f.data = line[6:]
			}
		}
	}()
	return resp, out
}

// next is the stream's next frame that isn't a comment, or a failure after d.
func next(t *testing.T, frames <-chan sseFrame, d time.Duration) sseFrame {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatal("the stream ended")
			}
			if f.event != "comment" {
				return f
			}
		case <-deadline:
			t.Fatalf("no event within %s", d)
		}
	}
}

func entryOf(t *testing.T, f sseFrame) index.Event {
	t.Helper()
	var e index.Event
	if f.event != "entry" || json.Unmarshal([]byte(f.data), &e) != nil || f.id != strconv.FormatInt(e.Index, 10) {
		t.Fatalf("not an entry whose id is its log index: %+v", f)
	}
	return e
}

// TestIndexStreamsEntriesAsTheyLand follows a live swarm and checks its event stream: a hello with the log's size,
// each new entry pushed within moments as /activity words it, pings that outlast the server's write timeout, a cap on
// streams that a closed one stops counting toward, and a reconnect that names the last event it saw being sent what
// it missed.
func TestIndexStreamsEntriesAsTheyLand(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(),
		DrandURL: fakeDrand(t), AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	founder := proto.NewKey()
	swarmURL, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000})
	fb := member(t, swarmURL, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })

	x := index.New(t.TempDir(), func() ([]string, error) { return []string{r.url}, nil })
	x.LocalPeers = true
	x.Refresh, x.CheckpointEvery = 300*time.Millisecond, 300*time.Millisecond
	x.MaxStreams, x.StreamPing = 1, 150*time.Millisecond
	goWait(t, ctx, func(ctx context.Context) { x.Run(ctx) })
	api := httptest.NewUnstartedServer(x.Handler())
	api.Config.WriteTimeout = 600 * time.Millisecond // a stream must outlive it
	api.Start()
	t.Cleanup(api.Close)
	streamURL := api.URL + "/v1/swarms/" + id + "/stream"

	for i := 0; ; i++ {
		if d, ok := x.Detail(id); ok && d.Followed && d.Entries >= 2 && x.Ready() {
			break
		}
		if i == 200 {
			t.Fatal("the index never followed the swarm")
		}
		time.Sleep(50 * time.Millisecond)
	}

	sctx, stop := context.WithCancel(ctx)
	resp, frames := openStream(t, sctx, streamURL, "")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" ||
		resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("stream: %s %v", resp.Status, resp.Header)
	}
	hello := next(t, frames, 2*time.Second)
	var h index.StreamHello
	if hello.event != "hello" || json.Unmarshal([]byte(hello.data), &h) != nil || h.Size < 2 || h.Replay != 0 ||
		h.Latest < 0 || hello.id != strconv.FormatInt(h.Latest, 10) {
		t.Fatalf("hello: %+v %+v", hello, h)
	}

	if resp, _ := openStream(t, ctx, streamURL, ""); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a stream past the cap: %s", resp.Status)
	}

	sent := time.Now()
	res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "Map the dunes", "starter": true}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	f := next(t, frames, 3*time.Second)
	e := entryOf(t, f)
	task := state.ShortID("t-", res.ID)
	if e.Kind != "task.create" || e.Task != task || e.TaskTitle != "Map the dunes" || e.Actor != "founder" ||
		e.Swarm != id || e.Text != "created a task" {
		t.Fatalf("the new task: %+v", e)
	}
	if lag := f.at.Sub(sent); lag > 1500*time.Millisecond {
		t.Errorf("the entry took %s to reach the stream", lag)
	}

	// Past the server's write timeout, pings keep the stream open, and it still carries what happens.
	time.Sleep(time.Second)
	pinged := false
	for len(frames) > 0 {
		if f := <-frames; f.event == "comment" && f.data == "ping" {
			pinged = true
		}
	}
	if !pinged {
		t.Error("a quiet stream should send pings")
	}
	alice := joined(t, ctx, swarmURL, id, "alice", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { alice.Follow(ctx) })
	if e := entryOf(t, next(t, frames, 3*time.Second)); e.Kind != "member.join" || e.Actor != "alice" {
		t.Fatalf("the join: %+v", e)
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	claim := entryOf(t, next(t, frames, 3*time.Second))
	if claim.Kind != "task.claim" || claim.Actor != "alice" || claim.Task != task || claim.TaskTitle != "Map the dunes" {
		t.Fatalf("the claim: %+v", claim)
	}
	stop()

	// The closed stream gave its place back, and a reconnect naming the task's creation is sent the join and the claim.
	var again <-chan sseFrame
	for i := 0; ; i++ {
		resp, frames := openStream(t, ctx, streamURL, strconv.FormatInt(e.Index, 10))
		if resp.StatusCode == http.StatusOK {
			again = frames
			break
		}
		if i == 40 {
			t.Fatalf("a closed stream still counts toward the cap: %s", resp.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	hello = next(t, again, 2*time.Second)
	if json.Unmarshal([]byte(hello.data), &h) != nil || h.Replay != 2 || h.Gap || hello.id != strconv.FormatInt(e.Index, 10) {
		t.Fatalf("the reconnect's hello: %+v %+v", hello, h)
	}
	if j, c := entryOf(t, next(t, again, time.Second)), entryOf(t, next(t, again, time.Second)); j.Kind != "member.join" ||
		c.Index != claim.Index {
		t.Fatalf("the replay: %+v then %+v", j, c)
	}

	// The stream sends each event as /activity lists it, but for its time, which /activity may already know.
	var activity []index.Event
	ar, err := http.Get(api.URL + "/v1/swarms/" + id + "/activity?limit=20")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(ar.Body)
	ar.Body.Close()
	if ar.StatusCode != http.StatusOK {
		t.Fatalf("/activity: %s %s", ar.Status, body)
	}
	if err := json.Unmarshal(body, &activity); err != nil {
		t.Fatalf("/activity: %v: %s", err, body)
	}
	var listed *index.Event
	for i := range activity {
		if activity[i].Index == claim.Index {
			listed = &activity[i]
		}
	}
	if listed == nil {
		t.Fatalf("/activity doesn't list the claim %d: %s", claim.Index, body)
	}
	streamed, a := claim, *listed
	streamed.Time, a.Time = "", ""
	if !reflect.DeepEqual(streamed, a) {
		t.Fatalf("the stream and /activity word the claim alike: %+v and %+v", claim, *listed)
	}
}
