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

// TestAcceptingAProtectedChangeIsThePersons checks that oas review --accept-protected, the accept of a change to what
// a repository's check protects, goes to the bridge only from the person's terminal, and that a review without it
// never asks for it.
func TestAcceptingAProtectedChangeIsThePersons(t *testing.T) {
	dir, err := os.MkdirTemp("", "oas-r")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var sent []bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /review", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task            string `json:"task"`
			AcceptProtected bool   `json:"accept_protected"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		sent = append(sent, in.AcceptProtected)
		w.Write([]byte(`{"id":"sha256:aa"}`))
	})
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	review := func(extra ...string) error {
		return runMember("review", append([]string{"t-1", "accept", "--note", "read the check change", "--dir", dir,
			"--json"}, extra...))
	}
	atTerminal(t, false)
	if err := review("--accept-protected"); err == nil || !strings.Contains(err.Error(), "the person's own decision") ||
		len(sent) != 0 {
		t.Fatalf("--accept-protected without a terminal: %v, sent %v", err, sent)
	}
	if err := review(); err != nil || len(sent) != 1 || sent[0] {
		t.Fatalf("an agent's plain accept: %v, sent %v", err, sent)
	}
	atTerminal(t, true)
	if err := review("--accept-protected"); err != nil || len(sent) != 2 || !sent[1] {
		t.Fatalf("the person's accept: %v, sent %v", err, sent)
	}
}
