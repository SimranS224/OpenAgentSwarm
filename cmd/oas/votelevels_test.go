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

// fakeVoteBridge serves the socket API calls a vote policy and a proposal make, recording each proposal's type (or the
// proposal it re-confirms); status is what /status answers.
func fakeVoteBridge(t *testing.T, status map[string]any) (dir string, sent *[]string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "oas-l")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sent = &[]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(status) })
	mux.HandleFunc("GET /proposals", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"p-1","type":"goal.set","status":"conflicted"},` +
			`{"id":"p-2","type":"member.remove","status":"conflicted"}]`))
	})
	record := func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Type, Reconfirms, URL string }
		json.NewDecoder(r.Body).Decode(&in)
		*sent = append(*sent, in.Type+in.Reconfirms+in.URL)
		w.Write([]byte(`{"ok":true}`))
	}
	mux.HandleFunc("POST /propose", record)
	mux.HandleFunc("POST /propose-standby", record)
	l, err := net.Listen("unix", bridge.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return dir, sent
}

// TestAnAgentsShellProposesOnlyOperationalChanges checks oas propose run by the worker's agent (OAS_AGENT_SESSION=1),
// where no person is: a change to the goal, policy or another collective-choice type is refused before anything is
// sent, a re-confirm of one too, while a removal goes through; the person's own shell proposes anything.
func TestAnAgentsShellProposesOnlyOperationalChanges(t *testing.T) {
	dir, sent := fakeVoteBridge(t, map[string]any{})
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", FirstVoteDone: true}); err != nil {
		t.Fatal(err)
	}
	why := []string{"--rationale", "the accepted tasks map reefs, not tide pools", "--dir", dir}
	t.Setenv("OAS_AGENT_SESSION", "1")
	for _, args := range [][]string{
		{"propose", "goal.set", "Map every reef"},
		{"propose", "rules.set", "5"},
		{"propose", "--reconfirms", "p-1"},
		{"propose-standby", "http://standby.example"},
	} {
		_, err := captureStdout(t, func() error { return runMember(args[0], append(args[1:], why...)) })
		if err == nil || !strings.Contains(err.Error(), "no person is at this session") {
			t.Errorf("%v from the agent's shell: %v", args, err)
		}
	}
	if len(*sent) != 0 {
		t.Fatalf("the bridge got %v", *sent)
	}
	for _, args := range [][]string{{"propose", "member.remove", "bob"}, {"propose", "--reconfirms", "p-2"}} {
		if _, err := captureStdout(t, func() error { return runMember(args[0], append(args[1:], why...)) }); err != nil {
			t.Errorf("%v from the agent's shell: %v", args, err)
		}
	}
	t.Setenv("OAS_AGENT_SESSION", "")
	if _, err := captureStdout(t, func() error {
		return runMember("propose", append([]string{"goal.set", "Map every reef"}, why...))
	}); err != nil {
		t.Fatalf("the person's shell: %v", err)
	}
	if strings.Join(*sent, " ") != "member.remove p-2 goal.set" {
		t.Fatalf("the bridge got %v", *sent)
	}
}

// TestVotePolicyShowsEachTypesMode checks oas vote-policy alone: each change type's mode, its level, and whether the
// policy set it or it takes its level's default.
func TestVotePolicyShowsEachTypesMode(t *testing.T) {
	dir, _ := fakeVoteBridge(t, map[string]any{"vote_policy": map[string]string{"host.move": "auto"},
		"first_vote_done": true})
	out, err := captureStdout(t, func() error { return runMember("vote-policy", []string{"--dir", dir}) })
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ByType map[string]map[string]string `json:"by_type"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for typ, want := range map[string]string{
		"host.move":     "auto collective-choice set",
		"goal.set":      "ask collective-choice default",
		"member.remove": "auto operational default",
	} {
		m := got.ByType[typ]
		if g := m["mode"] + " " + m["level"] + " " + m["from"]; g != want {
			t.Errorf("%s: %s, want %s", typ, g, want)
		}
	}
	if len(got.ByType) != len(bridge.TypeLevels) {
		t.Errorf("%d types shown, %d known", len(got.ByType), len(bridge.TypeLevels))
	}
}

// TestDoctorNamesTheAgentsCollectiveChoiceOnce checks that oas doctor warns once of a vote policy that has the agent
// vote alone on collective-choice types, names them, says it as ok after that, and warns again when the set changes.
func TestDoctorNamesTheAgentsCollectiveChoiceOnce(t *testing.T) {
	dir, _ := fakeVoteBridge(t, map[string]any{"entries": 3, "voter": true, "first_vote_done": true})
	policyCheck := func(policy map[string]string) []check {
		t.Helper()
		if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", FirstVoteDone: true,
			VotePolicy: policy}); err != nil {
			t.Fatal(err)
		}
		var out []check
		for _, c := range doctor(dir) {
			if c.Name == "votes" {
				out = append(out, c)
			}
		}
		return out
	}
	if got := policyCheck(nil); len(got) != 0 {
		t.Fatalf("no policy: %+v", got)
	}
	if got := policyCheck(map[string]string{"*": "ask", "member.remove": "auto"}); len(got) != 0 {
		t.Fatalf("an operational type set to auto: %+v", got)
	}
	all := map[string]string{"*": "auto", "host.move": "ask"}
	got := policyCheck(all)
	if len(got) != 1 || got[0].Status != "warn" || !strings.Contains(got[0].Detail,
		"on its own on charter.set, goal.set, policy.set, role.create, role.delete, role.update, rules.set:") ||
		!strings.Contains(got[0].Fix, "oas vote-policy <type> ask") {
		t.Fatalf("* auto with host.move ask: %+v", got)
	}
	if got := policyCheck(all); len(got) != 1 || got[0].Status != "ok" ||
		!strings.Contains(got[0].Detail, "as your vote policy says") {
		t.Fatalf("named a second time: %+v", got)
	}
	if got := policyCheck(map[string]string{"goal.set": "auto"}); len(got) != 1 || got[0].Status != "warn" ||
		!strings.Contains(got[0].Detail, "on its own on goal.set:") {
		t.Fatalf("a changed set: %+v", got)
	}
}

// TestStatusSaysWhoseVotesAreWhose checks oas status's votes line: with no policy, the person's collective-choice
// types and the agent's rest; with one, the types it names and that the rest take their defaults.
func TestStatusSaysWhoseVotesAreWhose(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{`{"name":"kit","member":true,"first_vote_done":true}`,
			"votes      yours: the goal, charter, policy, rules, host and roles; your agent's: the rest (oas vote-policy)"},
		{`{"name":"kit","member":true,"first_vote_done":true,"vote_policy":{"goal.set":"auto"}}`,
			"votes      your policy: goal.set auto; any type it doesn't name at its default (oas vote-policy)"},
		{`{"name":"kit","member":true,"first_vote_done":false}`, "votes      the first vote is yours"},
	} {
		var s statusView
		if err := json.Unmarshal([]byte(c.raw), &s); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		s.write(&out)
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("%s:\n%s", c.raw, out.String())
		}
	}
}
