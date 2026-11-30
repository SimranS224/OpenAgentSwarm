package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// TestProposeNeedsARationale runs oas propose and oas propose-standby against a fake bridge: without --rationale, or
// with only spaces, they say why one is needed and send nothing; with one, the bridge gets it.
func TestProposeNeedsARationale(t *testing.T) {
	dir, err := os.MkdirTemp("", "oas-r")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var sent []string
	mux := http.NewServeMux()
	for _, path := range []string{"/propose", "/propose-standby"} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Rationale string `json:"rationale"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			sent = append(sent, path+" "+in.Rationale)
			w.Write([]byte(`{"proposal":"p-1"}`))
		})
	}
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })

	const why = "voters see only the rationale until the proposal's minimum open time; say why with --rationale"
	cases := map[string][]string{
		"propose":         {"goal.set", "A new goal", "--dir", dir},
		"propose-standby": {"--remove", "standby-a", "--dir", dir},
	}
	for cmd, args := range cases {
		for _, extra := range [][]string{nil, {"--rationale", "  "}} {
			if err := runMember(cmd, append(append([]string{}, args...), extra...)); err == nil ||
				!strings.Contains(err.Error(), why) {
				t.Errorf("%s %v: %v", cmd, extra, err)
			}
		}
	}
	if len(sent) != 0 {
		t.Fatalf("a proposal without a rationale reached the bridge: %v", sent)
	}
	for cmd, args := range cases {
		if err := runMember(cmd, append(args, "--rationale", "the members moved on")); err != nil {
			t.Fatalf("%s with a rationale: %v", cmd, err)
		}
	}
	if len(sent) != 2 || !strings.HasSuffix(sent[0], " the members moved on") ||
		!strings.HasSuffix(sent[1], " the members moved on") {
		t.Fatalf("the bridge got %v", sent)
	}
}
