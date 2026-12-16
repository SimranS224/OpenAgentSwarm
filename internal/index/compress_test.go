package index

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestAcceptsGzip reads Accept-Encoding as RFC 9110 says: a coding named with a q above 0, or covered by * with
// one, and a named coding's q over the star's.
func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"":                              false,
		"gzip":                          true,
		"GZip":                          true,
		"x-gzip":                        true,
		"br, deflate":                   false,
		"gzip, deflate, br, zstd":       true,
		"gzip;q=0":                      false,
		"gzip; q=0.001":                 true,
		"gzip;q=0.000":                  false,
		"*":                             true,
		"*;q=0":                         false,
		"*, gzip;q=0":                   false,
		"gzip;q=0, *":                   false,
		"identity":                      false,
		"br;q=1.0, gzip;q=0.8, *;q=0.1": true,
		"gzip;q=nope":                   false,
		"gzip;q=NaN":                    false,
		"gzip;q=-1":                     false,
		";;,,=;q=,gzip;q":               true,
		"gzip;q=1.000":                  true,
		"gzip;q=1.001":                  false,
		"gzip;q=0.5000":                 false,
		"gzip;q=1e308":                  false,
		"gzip;q=0.1, gzip;q=0":          true,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if header != "" {
			r.Header.Set("Accept-Encoding", header)
		}
		if got := acceptsGzip(r); got != want {
			t.Errorf("Accept-Encoding %q: %v, want %v", header, got, want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Add("Accept-Encoding", "br")
	r.Header.Add("Accept-Encoding", "gzip")
	if !acceptsGzip(r) {
		t.Error("gzip in a second Accept-Encoding line")
	}
}

// TestCompressedAnswers gzips a JSON answer of GzipMin bytes or more for a reader that takes gzip, with its gzipped
// length and Vary on every JSON answer, and leaves a small one, an error's text, an answer already encoded and one
// the handler flushes as they go.
func TestCompressedAnswers(t *testing.T) {
	big := map[string]string{"text": strings.Repeat("swarm ", GzipMin)}
	jsonOf := func(v any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
	}
	for _, c := range []struct {
		name       string
		h          http.HandlerFunc
		accept     string
		zipped     bool
		vary, size bool
	}{
		{"a large answer, gzip taken", jsonOf(big), "gzip, br", true, true, true},
		{"a large answer, gzip not taken", jsonOf(big), "br", false, true, false},
		{"a large answer, no Accept-Encoding", jsonOf(big), "", false, true, false},
		{"a small answer", jsonOf(map[string]string{"a": "1"}), "gzip", false, true, true},
		{"an error", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, strings.Repeat("no ", GzipMin), http.StatusNotFound)
		}, "gzip", false, false, false},
		{"an answer already gzipped", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "gzip")
			raw, _ := json.Marshal(big)
			w.Write(gzipped(raw))
		}, "gzip", true, false, false},
		{"an answer written in parts", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			raw, _ := json.Marshal(big)
			for len(raw) > 0 {
				n := min(len(raw), 100)
				w.Write(raw[:n])
				raw = raw[n:]
			}
		}, "gzip", true, true, true},
		{"an answer flushed partway", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			raw, _ := json.Marshal(big)
			w.Write(raw[:len(raw)/2])
			http.NewResponseController(w).Flush()
			w.Write(raw[len(raw)/2:])
		}, "gzip", true, true, false},
	} {
		srv := httptest.NewServer(compressed(c.h))
		req, _ := http.NewRequest("GET", srv.URL+"/v1/x", nil)
		if c.accept != "" {
			req.Header.Set("Accept-Encoding", c.accept)
		}
		resp, err := (&http.Transport{DisableCompression: true}).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		srv.Close()
		if zipped := resp.Header.Get("Content-Encoding") == "gzip"; zipped != c.zipped {
			t.Errorf("%s: Content-Encoding %q", c.name, resp.Header.Get("Content-Encoding"))
			continue
		}
		if vary := slices.Contains(resp.Header.Values("Vary"), "Accept-Encoding"); vary != c.vary {
			t.Errorf("%s: Vary %q", c.name, resp.Header.Values("Vary"))
		}
		if c.size && resp.ContentLength != int64(len(body)) {
			t.Errorf("%s: Content-Length %d for %d bytes", c.name, resp.ContentLength, len(body))
		}
		if c.zipped {
			zr, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if body, err = io.ReadAll(zr); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
		}
		if resp.StatusCode == http.StatusOK && !json.Valid(body) {
			t.Errorf("%s: %.80q", c.name, body)
		}
	}
}
