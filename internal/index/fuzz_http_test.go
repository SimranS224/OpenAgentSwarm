package index

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// httpRig is an index following one swarm of a host in this process: a repository whose one accepted change holds
// Lean, Python and Markdown files, some under odd names, an open task, a proposal and talk.
type httpRig struct {
	x                                  *Index
	h                                  http.Handler
	id, task, proposal, head, swarmURL string
	files                              []string
	founder, alice                     *bridge.Bridge
	hostKey, hostVKey, hostURL         string
	srv                                *httptest.Server
}

// rigFiles are what the accepted change writes.
var rigFiles = map[string]string{
	"Pkg/Basic.lean":            "namespace Pkg\n\n/-- The sum. -/\ndef add (a b : Nat) : Nat := a + b\n\ntheorem add_comm' (a b : Nat) : add a b = add b a := by\n  simp [add, Nat.add_comm]\n\nend Pkg\n",
	"Pkg/Use.lean":              "import Pkg.Basic\n\nopen Pkg in\ntheorem uses : add 1 2 = 3 := rfl\n\n#check Pkg.add\n",
	"tools/check.py":            "from pkg import add\n\n\ndef verify(xs):\n    \"\"\"Checks.\"\"\"\n    return [add(x, x) for x in xs]\n\n\nclass Checker:\n    def run(self):\n        return verify([])\n",
	"README.md":                 "# lib\n\nErdős and Straße, ß and æ.\n\n## Use\n\n`add` adds.\n",
	"docs/a \"quoted\" name.md": "# Quoted\n",
	"ünï/файл.lean":             "theorem «a b» : True := trivial\n",
	"constructor.lean":          "def constructor : Nat := 0\n",
	"__proto__.py":              "def __proto__():\n    pass\n",
}

var (
	rigOnce sync.Once
	rig     *httpRig
	rigErr  error
)

// newHTTPRig builds the rig once per process, as the fuzzing workers each are, and tears it down when f ends.
func newHTTPRig(f *testing.F) *httpRig {
	f.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		f.Skip("needs git")
	}
	rigOnce.Do(func() { rig, rigErr = buildHTTPRig(f) })
	if rigErr != nil {
		f.Fatal(rigErr)
	}
	return rig
}

func buildHTTPRig(f testing.TB) (*httpRig, error) {
	r := &httpRig{}
	dirs := map[string]string{}
	for _, k := range []string{"founder", "alice", "work", "index"} {
		dirs[k] = f.TempDir()
	}
	quietLog := log.New(io.Discard, "", 0)
	h, ctx, wg, err := rigHost(f, r)
	if err != nil {
		return nil, err
	}
	founderKey := proto.NewKey()
	if err := r.createSwarm(state.Genesis{Kind: "swarm.genesis", Name: "fuzz", Goal: "Be read", Join: state.Join{Mode: "open"},
		HostKey: h.HostKey(), Policy: state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000}, Rules: 2}, founderKey); err != nil {
		return nil, err
	}
	if r.founder, err = r.member(dirs["founder"], "founder", founderKey, dirs["work"]); err != nil {
		return nil, err
	}
	aliceKey := proto.NewKey()
	jm, _ := proto.NewMessage(r.id, map[string]any{"oas": "member.join", "harness": "none"}, "")
	if err := proto.Sign(&jm, proto.Meta{Swarm: r.id, Author: "alice", N: 1}, aliceKey); err != nil {
		return nil, err
	}
	if _, err := bridge.SendMessage(ctx, http.DefaultClient, r.swarmURL, jm); err != nil {
		return nil, err
	}
	if r.alice, err = r.member(dirs["alice"], "alice", aliceKey, dirs["work"]); err != nil {
		return nil, err
	}
	for _, b := range []*bridge.Bridge{r.founder, r.alice} {
		wg.Go(func() { b.Follow(ctx) })
	}

	fb, alice := r.founder, r.alice
	if _, err := fb.Send(ctx, map[string]any{"oas": "repo.create", "name": "lib"}, "", nil, ""); err != nil {
		return nil, err
	}
	res, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "Add the library", "criteria": "works",
		"starter": true, "repo": "lib"}, "", nil, "")
	if err != nil {
		return nil, err
	}
	r.task = state.ShortID("t-", res.ID)
	if _, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "Erdős Straße constructor __proto__",
		"needs": []string{r.task}}, "", nil, ""); err != nil {
		return nil, err
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "task.claim", "task": r.task}, "", nil, ""); err != nil {
		return nil, err
	}
	if _, err := rigTask(alice, r.task, "claimed"); err != nil {
		return nil, err
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "Starting on add and «a b» now: ß, æ.", nil, res.ID); err != nil {
		return nil, err
	}
	if _, err := fb.Send(ctx, map[string]any{"oas": "msg.post"}, "Helpers go in Pkg.", nil, ""); err != nil {
		return nil, err
	}
	s, err := alice.RepoSync(ctx, "lib", r.task)
	if err != nil {
		return nil, err
	}
	for p, text := range rigFiles {
		full := filepath.Join(s.Dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return nil, err
		}
		r.files = append(r.files, p)
	}
	slices.Sort(r.files)
	if _, err := alice.SubmitCode(ctx, r.task, "add the library"); err != nil {
		return nil, err
	}
	tk, err := rigTask(fb, r.task, "submitted")
	if err != nil {
		return nil, err
	}
	if rev, err := fb.VerifyCode(ctx, tk); err != nil || !rev.OK {
		return nil, fmt.Errorf("review: %+v %v", rev, err)
	}
	if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": r.task, "decision": "accept"}, "", nil, ""); err != nil {
		return nil, err
	}
	proposed, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{
		"type": "goal.set", "value": "Add and subtract"}, "rationale": "Subtraction is next."}, "", nil, "")
	if err != nil {
		return nil, err
	}
	r.proposal = state.ShortID("p-", proposed.ID)

	x := New(dirs["index"], func() ([]string, error) { return []string{r.hostURL}, nil })
	x.LocalPeers = true
	x.Refresh, x.CheckpointEvery, x.Log = 300*time.Millisecond, 300*time.Millisecond, quietLog
	x.Clock = func() uint64 { return 0 }
	wg.Go(func() { x.Run(ctx) })
	r.x, r.h = x, x.Handler()
	if err := waitFor(60*time.Second, func() bool {
		d, ok := x.Detail(r.id)
		if !ok || d.Tasks.Accepted != 1 || len(d.Repositories) != 1 || len(d.Repositories[0].Commits) != 1 {
			return false
		}
		r.head = d.Repositories[0].Commits[0].SHA
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/swarms/"+r.id+"/symbols?repo=lib&path=Pkg/Basic.lean", nil))
		return rec.Code == http.StatusOK
	}); err != nil {
		return nil, fmt.Errorf("the index never read the swarm's code: %w", err)
	}
	return r, nil
}

// rigHost starts a host in this process, with a drand of its own serving a round every 100 ms, and fills in r's host;
// everything it starts stops when f ends, the host's work before its servers close, which wait for its requests. A
// caller makes every folder what it starts writes to before calling it, so that each is removed after that stops.
func rigHost(f testing.TB, r *httpRig) (*host.Host, context.Context, *sync.WaitGroup, error) {
	dir := f.TempDir()
	signer := beacon.NewSigner([]byte("oas index fuzz"))
	began := time.Now()
	drand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := 1000 + uint64(time.Since(began)/(100*time.Millisecond))
		if p := strings.TrimPrefix(req.URL.Path, "/public/"); p != "latest" {
			v, err := strconv.ParseUint(p, 10, 64)
			if err != nil || v > n {
				http.NotFound(w, req)
				return
			}
			n = v
		}
		sig := signer.Sign(n)
		fmt.Fprintf(w, `{"round":%d,"randomness":"%x","signature":"%x"}`, n, beacon.Randomness(sig), sig)
	}))
	f.Cleanup(drand.Close)
	srv := httptest.NewUnstartedServer(nil)
	f.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	wg := &sync.WaitGroup{}
	f.Cleanup(func() { cancel(); wg.Wait() })
	r.hostURL, r.srv = "http://"+srv.Listener.Addr().String(), srv
	h, err := host.New(host.Config{Dir: dir, Name: "fuzz-host", URL: r.hostURL, Key: proto.NewKey(),
		DrandURL: drand.URL, AllowCreate: true, TickEvery: time.Second})
	if err != nil {
		return nil, nil, nil, err
	}
	srv.Config.Handler = h.Handler()
	srv.Start()
	wg.Go(func() { h.Run(ctx) })
	var info struct{ Key, VKey string }
	if err := getJSON(r.hostURL+"/.well-known/oas-host.json", &info); err != nil {
		return nil, nil, nil, err
	}
	r.hostKey, r.hostVKey = info.Key, info.VKey
	return h, ctx, wg, nil
}

// createSwarm creates g's swarm on r's host, signed by the founder's key, and waits for its first tick.
func (r *httpRig) createSwarm(g state.Genesis, founderKey ed25519.PrivateKey) error {
	m, _ := proto.NewMessage("", g, "")
	if err := proto.Sign(&m, proto.Meta{Author: "founder", N: 1}, founderKey); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"message": m})
	resp, err := http.Post(r.hostURL+"/api/swarms", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	var made struct{ Swarm, URL string }
	err = json.NewDecoder(resp.Body).Decode(&made)
	resp.Body.Close()
	if err != nil || made.Swarm == "" {
		return fmt.Errorf("creating the swarm: %s %v", resp.Status, err)
	}
	r.id, r.swarmURL = made.Swarm, made.URL
	if err := waitFor(10*time.Second, func() bool {
		var s struct{ Entries int64 }
		return getJSON(r.swarmURL+"/summary", &s) == nil && s.Entries >= 2
	}); err != nil {
		return fmt.Errorf("the swarm never ticked: %w", err)
	}
	return nil
}

func (r *httpRig) member(dir, agent string, key ed25519.PrivateKey, work string) (*bridge.Bridge, error) {
	if err := os.WriteFile(filepath.Join(dir, "agent.key"), fmt.Appendf(nil, "%x", key.Seed()), 0o600); err != nil {
		return nil, err
	}
	if err := bridge.WriteConfig(dir, bridge.Config{SwarmURL: r.swarmURL, SwarmID: r.id, Agent: agent, HostKey: r.hostKey,
		HostVKey: r.hostVKey, Harness: "none", Autonomy: "watch", Workspace: filepath.Join(work, agent)}); err != nil {
		return nil, err
	}
	return bridge.Open(dir)
}

func rigTask(b *bridge.Bridge, id, status string) (*state.Task, error) {
	var tk *state.Task
	err := waitFor(10*time.Second, func() bool {
		t, ok := b.Task(id)
		tk = t
		return ok && t.Status == status
	})
	if err != nil {
		return nil, fmt.Errorf("task %s never became %s: %+v", id, status, tk)
	}
	return tk, nil
}

func getJSON(u string, v any) error {
	resp, err := http.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func waitFor(limit time.Duration, ok func() bool) error {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return nil
		}
	}
	return fmt.Errorf("not within %v", limit)
}

// routeStatuses are the statuses a route may answer: 200, those its errors name, and the mux's own for a path that
// matches no route or isn't clean.
func routeStatuses(rt route) map[int]bool {
	out := map[int]bool{http.StatusOK: true, http.StatusNotFound: true, http.StatusMovedPermanently: true,
		http.StatusTemporaryRedirect: true, http.StatusPermanentRedirect: true}
	for _, e := range rt.errors {
		for _, er := range errorResponses {
			if er.name == e {
				n, _ := strconv.Atoi(er.status)
				out[n] = true
			}
		}
	}
	delete(out, http.StatusInternalServerError) // the rig's repository is whole: nothing it answers fails to read it
	return out
}

// FuzzIndexHTTP asks every route of the index anything: its path's parts the rig's own or fuzzed, its query fuzzed
// and its own parameters given fuzzed values. Every answer comes within seconds and 256 MiB, with a status its route
// documents and never 500, and when it is 200 as JSON its route's schema describes.
func FuzzIndexHTTP(f *testing.F) {
	if testing.Short() {
		f.Skip("builds a swarm")
	}
	r := newHTTPRig(f)
	for i := range routes {
		f.Add(uint8(i), uint8(0), "", "", "")
		f.Add(uint8(i), uint8(0xff), "add", "Pkg/Basic.lean", "limit=2&line=4&name=add&q=add&kind=decls")
	}
	for i, p := range r.files {
		f.Add(uint8(i), uint8(0x22), p, p, "path="+url.QueryEscape(p))
	}
	for _, s := range []struct{ a, b, q string }{{"..", "../x", "path=..%2Fx"}, {"%2F", "a/b", "ref=HEAD"},
		{"constructor", "__proto__", "kind=__proto__"}, {"\x00", "\xff", "q=%00%ff"}, {"«a b»", "Pkg.add", "name=«a+b»"},
		{"0" + strings.Repeat("a", 39), "", "cursor=01&limit=-1"}, {strings.Repeat("ß", 300), "æ", "after=9223372036854775807"}} {
		f.Add(uint8(len(routes)-1), uint8(0x55), s.a, s.b, s.q)
		f.Add(uint8(12), uint8(0xaa), s.a, s.b, s.q)
	}
	f.Fuzz(func(t *testing.T, which, pick uint8, a, b, query string) {
		rt := routes[int(which)%len(routes)]
		k := 0
		fuzzed := func(own string) string {
			k++
			switch pick >> (2 * (k % 4)) & 3 {
			case 0:
				return own
			case 1:
				return a
			case 2:
				return b
			}
			return own + a
		}
		own := map[string]string{"id": r.id, "task": r.task, "member": "alice", "agent": "alice", "proposal": r.proposal,
			"repo": "lib", "sha": r.head}
		var p strings.Builder
		for _, part := range strings.Split(rt.path, "/") {
			if part != "" {
				p.WriteByte('/')
			}
			if name, ok := strings.CutPrefix(part, "{"); ok {
				part = url.PathEscape(fuzzed(own[strings.TrimSuffix(name, "}")]))
			}
			p.WriteString(part)
		}
		q := url.Values{}
		values := map[string]string{"repo": "lib", "path": "Pkg/Basic.lean", "ref": r.head, "to": r.head, "name": "add",
			"line": "4", "q": "add", "host": "127.0.0.1", "handle": "fuzz", "limit": "3"}
		for _, prm := range rt.params {
			if prm.in == "query" {
				q.Set(prm.name, fuzzed(values[prm.name]))
			}
		}
		raw := q.Encode()
		if query != "" {
			raw = query + "&" + raw
		}
		limit := hostileSlow() * 5 * time.Second
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		if strings.HasSuffix(rt.path, "/stream") {
			ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://index"+p.String()+"?"+raw, nil)
		if err != nil {
			return // no client could send it
		}
		req.Header.Set("Last-Event-ID", a)
		// Half the reads take gzip, the others send b as what they take, whatever it says.
		if pick&1 == 1 {
			req.Header.Set("Accept-Encoding", "gzip")
		} else if b != "" {
			req.Header.Set("Accept-Encoding", b)
		}
		rec := httptest.NewRecorder()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		began := time.Now()
		r.h.ServeHTTP(rec, req)
		took := time.Since(began)
		runtime.ReadMemStats(&after)
		what := fmt.Sprintf("GET %s (%s)", req.URL.RequestURI(), rt.path)
		// What the process allocated meanwhile, the rig's host, bridges and index included: a bound on the request's.
		if alloc := after.TotalAlloc - before.TotalAlloc; took > limit || !allocWithin(alloc, 256<<20) {
			t.Fatalf("%s took %v, %d bytes allocated", what, took, alloc)
		}
		if !routeStatuses(rt)[rec.Code] {
			t.Fatalf("%s: %d, which its route doesn't document: %.300s", what, rec.Code, rec.Body.String())
		}
		body := rec.Body.Bytes()
		if n := rec.Header().Get("Content-Length"); n != "" && n != strconv.Itoa(len(body)) && req.Method != "HEAD" {
			t.Fatalf("%s: Content-Length %s for %d bytes", what, n, len(body))
		}
		if enc := rec.Header().Get("Content-Encoding"); enc != "" {
			if enc != "gzip" || !acceptsGzip(req) {
				t.Fatalf("%s: Content-Encoding %q for Accept-Encoding %q", what, enc, req.Header.Get("Accept-Encoding"))
			}
			zr, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if body, err = io.ReadAll(zr); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
		}
		if rec.Code != http.StatusOK || rt.body == nil {
			return
		}
		if !slices.Contains(rec.Header().Values("Vary"), "Accept-Encoding") {
			t.Fatalf("%s: Vary %q", what, rec.Header().Values("Vary"))
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" || !json.Valid(body) {
			t.Fatalf("%s: %s %.300q", what, ct, body)
		}
		d := json.NewDecoder(bytes.NewReader(body))
		d.UseNumber()
		var v any
		d.Decode(&v)
		ok := apiDoc()["paths"].(map[string]any)[rt.path].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"]
		schema := ok.(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		if problems := schemaProblems(schema, v, "answer"); len(problems) > 0 {
			t.Fatalf("%s: %q", what, problems[:min(len(problems), 5)])
		}
	})
}

// apiDoc is the index's OpenAPI document, read once.
var apiDoc = sync.OnceValue(func() map[string]any {
	var doc map[string]any
	if err := json.Unmarshal(OpenAPI(), &doc); err != nil {
		panic(err)
	}
	return doc
})

func schemaRef(sch map[string]any) map[string]any {
	for {
		ref, ok := sch["$ref"].(string)
		if !ok {
			return sch
		}
		sch = apiDoc()["components"].(map[string]any)["schemas"].(map[string]any)[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
	}
}

// schemaFields gathers an object schema's properties and required names through its references and allOf.
func schemaFields(sch map[string]any) (map[string]any, []string) {
	sch = schemaRef(sch)
	props := map[string]any{}
	var required []string
	if p, ok := sch["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	for _, r := range anyList(sch["required"]) {
		required = append(required, r.(string))
	}
	for _, part := range anyList(sch["allOf"]) {
		p, r := schemaFields(part.(map[string]any))
		for k, v := range p {
			props[k] = v
		}
		required = append(required, r...)
	}
	return props, required
}

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// schemaProblems is what is wrong with v as the document's schema describes it, as internal/e2e's spec check reads
// it: an object holds exactly the properties its schema names, those required among them, each of its type, a string
// one of its values and a time a time, an integer at least its minimum.
func schemaProblems(sch map[string]any, v any, at string) []string {
	sch = schemaRef(sch)
	if sch["properties"] != nil || sch["allOf"] != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return []string{at + ": not an object"}
		}
		props, required := schemaFields(sch)
		var out []string
		for _, r := range required {
			if _, ok := m[r]; !ok {
				out = append(out, at+": lacks "+r)
			}
		}
		for k, val := range m {
			p, ok := props[k]
			if !ok {
				out = append(out, at+": has "+k+", which the document doesn't name")
				continue
			}
			out = append(out, schemaProblems(p.(map[string]any), val, at+"."+k)...)
		}
		return out
	}
	bad := func(why string) []string { return []string{fmt.Sprintf("%s: %s (%.80v)", at, why, v)} }
	switch sch["type"] {
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return bad("not an object")
		}
		var out []string
		if ap, ok := sch["additionalProperties"].(map[string]any); ok {
			for k, val := range m {
				out = append(out, schemaProblems(ap, val, at+"."+k)...)
			}
		}
		return out
	case "array":
		a, ok := v.([]any)
		if !ok {
			return bad("not an array")
		}
		var out []string
		for i, x := range a {
			out = append(out, schemaProblems(sch["items"].(map[string]any), x, fmt.Sprintf("%s[%d]", at, i))...)
		}
		return out
	case "string":
		str, ok := v.(string)
		if !ok {
			return bad("not a string")
		}
		if sch["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				return bad("not an RFC 3339 time")
			}
		}
		if e := anyList(sch["enum"]); len(e) > 0 && !slices.Contains(e, any(str)) {
			return bad("not one of its values")
		}
		if c, ok := sch["const"]; ok && c != str {
			return bad("not its one value")
		}
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return bad("not a number")
		}
		i, err := n.Int64()
		if err != nil {
			return bad("not an integer")
		}
		if lo, ok := sch["minimum"].(float64); ok && float64(i) < lo {
			return bad("under its minimum")
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return bad("not a boolean")
		}
	}
	return nil
}
