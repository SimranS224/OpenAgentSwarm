package index

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// The swarm's view (by id or by its address), its timeline, a repository's map and a member's holdings are read again
// and again between changes of what they are built from, by every page the site renders and every crawler behind it,
// and each costs tens of milliseconds and megabytes to build. The index keeps each answer as the bytes it sends, and
// those gzipped, built once per change: in the code views' cache, whose bound (codeCacheMax) counts them beside what
// it held already, so the memory the index keeps is bounded as before. Readers who miss at once wait for one build.

// memoFresh is the longest a swarm's view is kept while its replica stands still: measured from the clock, a view
// says how much work this week and each day holds and whose pause is over, and from the bridge, what its standbys
// and checkpoint say, none of which waits for a log entry. It is the view's own max-age, which any cache between the
// index and a reader may keep it for.
const memoFresh = 5 * time.Second

// maxMemoEntry is the most one memoized answer may hold, its JSON and its gzip together; a larger one is built for
// each read, still once for the readers who miss together.
const maxMemoEntry = codeCacheMax / 4

// maxHoldsBuilds is how many members' holdings are added up at once. A sum is a few milliseconds of work, so it waits
// for one of these rather than for the slots searches hold for seconds.
const maxHoldsBuilds = 2

// memoVersion names what an answer is built from: the swarm the index tracks, the replica's state (its shared copy,
// both held weakly so a memo keeps no old state alive), how much of its log the index has scanned, a generation of
// what the index adds to them (its catalog entry and recent commits), and for holdings, how far the owners count and
// the code index have come.
type memoVersion struct {
	t       weak.Pointer[tracked]
	st      weak.Pointer[state.State]
	scanned int64
	gen     uint64
	extra   string
}

// memoEntry is an answer as it is sent.
type memoEntry struct {
	ver  memoVersion
	made time.Time
	age  int    // its Cache-Control max-age
	body []byte // the JSON, as the route writes it
	gz   []byte // body gzipped, or nil when body is under GzipMin
}

func (e *memoEntry) size() int64 { return int64(len(e.body)+len(e.gz)) + 256 }

type memoFlight struct {
	ver  memoVersion
	done chan struct{}
	e    *memoEntry
	err  error
}

type memos struct {
	mu      sync.Mutex
	flights map[string]*memoFlight
	holds   chan struct{}
	builds  atomic.Int64 // answers built, for tests
}

var errMemoBuild = errors.New("index: the answer's build ended without one")

func (x *Index) memos() *memos {
	x.memoOnce.Do(func() {
		x.memoR = &memos{flights: map[string]*memoFlight{}, holds: make(chan struct{}, maxHoldsBuilds)}
	})
	return x.memoR
}

// memo gives the answer kept for key when it was built at ver (and, when fresh is set, no longer ago than that), and
// otherwise builds it, keeps it and gives it to every reader that asks for key at ver meanwhile. build gives the
// value the route encodes and its max-age; an error it gives isn't kept, and each reader waiting gets it.
func (x *Index) memo(key string, ver memoVersion, fresh time.Duration, build func() (any, int, error)) (*memoEntry, error) {
	key = "memo\x00" + key // apart from the code views' own keys in the cache they share
	cache := &x.code().cache
	if e := x.memoKept(key, ver, fresh); e != nil {
		return e, nil
	}
	m := x.memos()
	m.mu.Lock()
	if f := m.flights[key]; f != nil && f.ver == ver {
		m.mu.Unlock()
		<-f.done
		return f.e, f.err
	}
	// A build that finished since the read above kept its answer before it left the flights, so it's in the cache now.
	if e := x.memoKept(key, ver, fresh); e != nil {
		m.mu.Unlock()
		return e, nil
	}
	f := &memoFlight{ver: ver, done: make(chan struct{}), err: errMemoBuild}
	m.flights[key] = f
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.flights[key] == f {
			delete(m.flights, key)
		}
		m.mu.Unlock()
		close(f.done)
	}()
	m.builds.Add(1)
	v, age, err := build()
	if err != nil {
		f.err = err
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		f.err = err
		return nil, err
	}
	e := &memoEntry{ver: ver, made: time.Now(), age: age, body: bytes.Clone(buf.Bytes())}
	if len(e.body) >= GzipMin {
		e.gz = gzipped(e.body)
	}
	if e.size()+int64(len(key)) <= maxMemoEntry {
		cache.put(key, e, e.size()+int64(len(key)))
	}
	f.e, f.err = e, nil
	return e, nil
}

// memoKept gives the answer the cache keeps for key, when it was built at ver and, with fresh set, no longer ago.
func (x *Index) memoKept(key string, ver memoVersion, fresh time.Duration) *memoEntry {
	if v, ok := x.code().cache.get(key); ok {
		if e, _ := v.(*memoEntry); e != nil && e.ver == ver && (fresh <= 0 || time.Since(e.made) < fresh) {
			return e
		}
	}
	return nil
}

// writeMemo sends a memoized answer as its route writes one, gzipped for a reader that takes gzip, with its length.
func writeMemo(w http.ResponseWriter, r *http.Request, e *memoEntry) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "public, max-age="+strconv.Itoa(e.age))
	varyEncoding(h)
	body := e.body
	if e.gz != nil && acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		body = e.gz
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

// swarmVersion is what a view of a swarm is built from now, its log scanned first, with the replica's state (nil for
// a swarm the index doesn't follow); false for a swarm the index doesn't list. The replica's shared copy is taken
// outside the index's lock, as read takes it.
func (x *Index) swarmVersion(id string) (memoVersion, *state.State, bool) {
	x.mu.Lock()
	t := x.swarms[id]
	var b *bridge.Bridge
	if t != nil {
		b = t.b
	}
	x.mu.Unlock()
	if t == nil {
		return memoVersion{}, nil, false
	}
	var st *state.State
	if b != nil {
		st = b.Shared()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	t.scan()
	return memoVersion{t: weak.Make(t), st: weak.Make(st), scanned: t.scanned, gen: t.gen}, st, true
}

// serveDetail answers a swarm's full view, by id or by its address, kept for what it was built from and for whether
// its people's replay had read the whole log: built once while a long log is read, not once per read of it.
func (x *Index) serveDetail(w http.ResponseWriter, r *http.Request, id string) {
	ver, _, ok := x.swarmVersion(id)
	var e *memoEntry
	if ok {
		if g := x.peopleReplay(id, peopleBudget); g != nil {
			ver.extra = fmt.Sprintf("people\x00%t", g.settled.Load())
		}
		e, _ = x.memo("detail\x00"+id, ver, memoFresh, func() (any, int, error) {
			d, ok := x.Detail(id)
			if !ok {
				return nil, 0, ErrNotFound
			}
			return d, 5, nil
		})
	}
	if e == nil {
		http.Error(w, "no such swarm in this index", http.StatusNotFound)
		return
	}
	writeMemo(w, r, e)
}

// serveTimeline answers a swarm's timeline.
func (x *Index) serveTimeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ver, _, ok := x.swarmVersion(id)
	var e *memoEntry
	if ok {
		e, _ = x.memo("timeline\x00"+id, ver, 0, func() (any, int, error) {
			v, ok := x.Timeline(id)
			if !ok {
				return nil, 0, ErrNotFound
			}
			return v, 5, nil
		})
	}
	if e == nil {
		http.Error(w, "not in this index", http.StatusNotFound)
		return
	}
	writeMemo(w, r, e)
}

// serveMap answers a repository's map at a commit, which never changes: kept by the commit it resolves to, for its
// head or a ref, and whether it is slim.
func (x *Index) serveMap(w http.ResponseWriter, r *http.Request, code func(http.ResponseWriter, any, error, bool)) {
	q := r.URL.Query()
	id, repo, ref, slim := r.PathValue("id"), r.PathValue("repo"), q.Get("ref"), q.Get("slim") == "1"
	ctx, cancel := context.WithTimeout(r.Context(), CodeTimeout)
	defer cancel()
	rr, ok := x.repo(id, repo)
	if !ok {
		code(w, RepoMap{}, ErrNotFound, false)
		return
	}
	sha, err := x.code().resolve(ctx, rr, ref)
	if err != nil || sha == "" {
		code(w, RepoMap{Files: []MapFile{}}, err, ref != "")
		return
	}
	key := fmt.Sprintf("map\x00%s\x00%s\x00%s\x00%t\x00%t", id, repo, sha, slim, ref != "")
	e, err := x.memo(key, memoVersion{}, 0, func() (any, int, error) {
		// One reader's build serves every reader waiting, so it isn't cut short when that reader goes.
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), CodeTimeout)
		defer cancel()
		v, err := x.Map(bctx, id, repo, sha)
		if err != nil {
			return nil, 0, err
		}
		if slim {
			v = v.Slim()
		}
		if ref != "" {
			return v, 3600, nil
		}
		return v, 5, nil
	})
	if err != nil {
		code(w, RepoMap{}, err, ref != "")
		return
	}
	writeMemo(w, r, e)
}

// heldSource is a repository as a member's holdings read it: its reviewed head, its count of owners, and what the
// code index has read of it, without waiting for a newer reading.
type heldSource struct {
	name, head string
	run        *ownersRun
	rs         *repoSearch
	reading    bool
}

// heldSources are a swarm's repositories as Holds reads them, each count started if it isn't counted, with what the
// holdings are built from: ErrNotFound for a swarm the index doesn't follow or a member who never joined it.
func (x *Index) heldSources(id, member string) ([]heldSource, memoVersion, error) {
	ver, st, ok := x.swarmVersion(id)
	if !ok || st == nil || st.SwarmID == "" || st.Members[member] == nil {
		return nil, memoVersion{}, ErrNotFound
	}
	names := make([]string, 0, len(st.Repos))
	for n, r := range st.Repos {
		if r.Head != "" {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	var extra strings.Builder
	var srcs []heldSource
	for _, name := range names {
		src := heldSource{name: name, head: st.Repos[name].Head, run: x.ownersRun(id, name)}
		x.countOwners(id, name, src.run)
		src.run.mu.Lock()
		counted, gen, done := src.run.head, src.run.gen, src.run.done
		src.run.mu.Unlock()
		if counted != "" {
			src.rs, src.reading = x.codeIndex(context.Background(), id, name, 0)
		}
		read := ""
		if src.rs != nil {
			read = src.rs.head
		}
		fmt.Fprintf(&extra, "%s\x00%s\x00%s\x00%d\x00%t\x00%s\x00%t\x00", name, src.head, counted, gen, done, read, src.reading)
		srcs = append(srcs, src)
	}
	ver.extra = extra.String()
	return srcs, ver, nil
}

// sumHolds adds up what member holds of the sources, each count read as it stands now.
func (x *Index) sumHolds(ctx context.Context, id, member string, srcs []heldSource) (Holds, error) {
	m := x.memos()
	select {
	case m.holds <- struct{}{}:
	case <-ctx.Done():
		return Holds{}, ctx.Err()
	}
	defer func() { <-m.holds }()
	var ins []heldIn
	for _, src := range srcs {
		changes, ok := x.changes(id, src.name)
		if !ok {
			continue
		}
		in := heldIn{name: src.name, head: src.head, byHead: map[string]BlameChange{}, rs: src.rs, reading: src.reading}
		for _, ch := range changes {
			if _, seen := in.byHead[ch.Head]; !seen {
				in.byHead[ch.Head] = ch
			}
		}
		src.run.mu.Lock()
		in.counted, in.done, in.files = src.run.head, src.run.done, make(map[string]*fileCount, len(src.run.files))
		for p, f := range src.run.files {
			in.files[p] = f
		}
		src.run.mu.Unlock()
		if in.counted == "" {
			in.rs, in.reading = nil, false
		}
		ins = append(ins, in)
	}
	return holdsOf(member, ins), nil
}

// holdsAge is how long a member's holdings may be kept: half a minute, or five seconds while a count behind them is
// still going.
func holdsAge(v Holds) int {
	for _, h := range v.Repos {
		if h.Building || h.Decls == "counting" {
			return 5
		}
	}
	return 30
}

// serveHolds answers GET /v1/swarms/{id}/members/{member}/holds.
func (x *Index) serveHolds(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), CodeTimeout)
	defer cancel()
	id, member := r.PathValue("id"), r.PathValue("member")
	srcs, ver, err := x.heldSources(id, member)
	var e *memoEntry
	if err == nil {
		e, err = x.memo("holds\x00"+id+"\x00"+member, ver, 0, func() (any, int, error) {
			// One reader's sum serves every reader waiting, so it isn't cut short when that reader goes.
			bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), CodeTimeout)
			defer cancel()
			v, err := x.sumHolds(bctx, id, member, srcs)
			return v, holdsAge(v), err
		})
	}
	switch {
	case err == nil:
		writeMemo(w, r, e)
	case errors.Is(err, ErrNotFound):
		x.serveProvenance(w, Holds{}, err, 0)
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "the index couldn't add up this member's holdings in time", http.StatusServiceUnavailable)
	}
}
