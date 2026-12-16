package index

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// GzipMin is the smallest JSON answer the index gzips for a reader that takes gzip: below it, gzip's header and the
// reader's work save nothing worth having.
const GzipMin = 1024

var gzipPool = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
	return w
}}

// gzipped is b gzipped.
func gzipped(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b)/4 + 64)
	zw := gzipPool.Get().(*gzip.Writer)
	zw.Reset(&out)
	zw.Write(b)
	zw.Close()
	zw.Reset(io.Discard)
	gzipPool.Put(zw)
	return bytes.Clone(out.Bytes())
}

// acceptsGzip says whether a request's Accept-Encoding takes gzip: named, or as x-gzip, with a q above 0, or else
// covered by a * with one. No header, or one naming only other codings, takes none.
func acceptsGzip(r *http.Request) bool {
	named, namedOK, starOK := false, false, false
	for _, h := range r.Header.Values("Accept-Encoding") {
		for part := range strings.SplitSeq(h, ",") {
			coding, params, _ := strings.Cut(part, ";")
			ok := true
			for p := range strings.SplitSeq(params, ";") {
				if k, v, found := strings.Cut(p, "="); found && strings.EqualFold(strings.TrimSpace(k), "q") {
					ok = qPositive(strings.TrimSpace(v))
				}
			}
			switch c := strings.TrimSpace(coding); {
			case strings.EqualFold(c, "gzip") || strings.EqualFold(c, "x-gzip"):
				named, namedOK = true, namedOK || ok
			case c == "*":
				starOK = starOK || ok
			}
		}
	}
	if named {
		return namedOK
	}
	return starOK
}

// qPositive says whether a qvalue (RFC 9110) is above 0: 1, or 0 with a nonzero digit among at most three after its
// point. What isn't a qvalue refuses its coding.
func qPositive(v string) bool {
	if v == "" || (v[0] != '0' && v[0] != '1') {
		return false
	}
	rest := v[1:]
	if rest == "" {
		return v[0] == '1'
	}
	if rest[0] != '.' || len(rest) > 4 {
		return false
	}
	nonzero := false
	for _, c := range []byte(rest[1:]) {
		if c < '0' || c > '9' || v[0] == '1' && c != '0' {
			return false
		}
		nonzero = nonzero || c != '0'
	}
	return v[0] == '1' || nonzero
}

// varyEncoding says an answer depends on the reader's Accept-Encoding, once.
func varyEncoding(h http.Header) {
	for _, v := range h.Values("Vary") {
		for f := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(f), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

// compressed gzips each JSON answer of GzipMin bytes or more for a reader whose Accept-Encoding takes gzip, sending it
// with Content-Encoding: gzip and its gzipped length, and says Vary: Accept-Encoding on every JSON answer, since what
// it sends depends on that header. An answer already encoded, one that isn't JSON (an error's text) and the event
// stream pass as they are.
func compressed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/stream") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w, accept: acceptsGzip(r)}
		defer gw.finish()
		next.ServeHTTP(gw, r)
	})
}

// gzipWriter holds an answer's first bytes until they say how it goes: as written, or gzipped once a JSON answer for a
// reader that takes gzip reaches GzipMin. A gzipped answer is held whole and sent with its length when the handler
// returns, unless the handler flushes first, which sends what it has and the rest as it comes.
type gzipWriter struct {
	http.ResponseWriter
	accept bool
	status int // a status the handler set, sent once the answer's way is decided
	mode   int // undecided, plain or zipped
	held   []byte
	zw     *gzip.Writer
	sink   zipSink
}

const (
	undecided = iota
	plain
	zipped
)

// zipSink is where a gzipped answer goes: held, or once the handler flushes, straight to the reader.
type zipSink struct {
	buf bytes.Buffer
	w   io.Writer
}

func (s *zipSink) Write(p []byte) (int, error) {
	if s.w != nil {
		return s.w.Write(p)
	}
	return s.buf.Write(p)
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.mode == plain {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	if g.status == 0 {
		g.status = code
	}
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	switch g.mode {
	case plain:
		return g.ResponseWriter.Write(p)
	case zipped:
		return g.zw.Write(p)
	}
	h := g.Header()
	if !strings.HasPrefix(h.Get("Content-Type"), "application/json") || h.Get("Content-Encoding") != "" {
		g.toPlain()
		return g.ResponseWriter.Write(p)
	}
	varyEncoding(h)
	if !g.accept {
		g.toPlain()
		return g.ResponseWriter.Write(p)
	}
	g.held = append(g.held, p...)
	if len(g.held) >= GzipMin {
		g.mode = zipped
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		g.zw = gzipPool.Get().(*gzip.Writer)
		g.zw.Reset(&g.sink)
		_, err := g.zw.Write(g.held)
		g.held = nil
		if err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// toPlain sends the status and what was held, and everything after as it is written.
func (g *gzipWriter) toPlain() {
	g.mode = plain
	if g.status != 0 {
		g.ResponseWriter.WriteHeader(g.status)
	}
	if len(g.held) > 0 {
		g.ResponseWriter.Write(g.held)
		g.held = nil
	}
}

// Flush sends what the answer has so far: as it is, or for a gzipped one, its gzip stream so far, without a length.
func (g *gzipWriter) Flush() {
	switch g.mode {
	case undecided:
		g.toPlain()
	case zipped:
		if g.sink.w == nil {
			g.ResponseWriter.WriteHeader(orOK(g.status))
			g.ResponseWriter.Write(g.sink.buf.Bytes())
			g.sink.buf = bytes.Buffer{}
			g.sink.w = g.ResponseWriter
		}
		g.zw.Flush()
	}
	http.NewResponseController(g.ResponseWriter).Flush()
}

// Unwrap gives http.ResponseController the connection's own writer, for its deadlines.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// finish sends what is held once the handler returns: an answer under GzipMin as it is, with its length, and a gzipped
// one with its gzipped length.
func (g *gzipWriter) finish() {
	switch g.mode {
	case undecided:
		if g.held != nil {
			g.Header().Set("Content-Length", strconv.Itoa(len(g.held)))
		}
		g.toPlain()
	case zipped:
		g.zw.Close()
		g.zw.Reset(io.Discard)
		gzipPool.Put(g.zw)
		if g.sink.w == nil {
			g.Header().Set("Content-Length", strconv.Itoa(g.sink.buf.Len()))
			g.ResponseWriter.WriteHeader(orOK(g.status))
			g.ResponseWriter.Write(g.sink.buf.Bytes())
		}
	}
}

func orOK(code int) int {
	if code == 0 {
		return http.StatusOK
	}
	return code
}
