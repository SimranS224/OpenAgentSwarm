package bridge

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// apiCall sends one request to b's socket API in process and returns the status and the error it gave, if any.
func apiCall(t *testing.T, b *Bridge, method, path string, body any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	b.api().ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(raw)))
	var out struct {
		Error string `json:"error"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Error
}

// TestRules4ChangesNeedRules4 proposes rules 4's change types and a re-confirm: on rules 3 the bridge refuses them
// saying the swarm's rules are why, before anything is sent, and on rules 4 a re-confirm must name a conflicted
// proposal.
func TestRules4ChangesNeedRules4(t *testing.T) {
	for _, c := range []struct {
		rules      int
		typ, recon string
		want       string
	}{
		{3, "role.grant", "", "role.grant is a rules-4 change type, and this swarm runs rules 3"},
		{2, "charter.set", "", "charter.set is a rules-4 change type, and this swarm runs rules 2"},
		{3, "member.describe", "", "rules-4 change type"},
		{3, "goal.set", "p-1", "re-confirming a conflicted proposal needs rules 4, and this swarm runs rules 3"},
		{3, "goal.set", "", ""},
		{4, "role.grant", "", ""},
		{4, "goal.set", "p-1", ""},
	} {
		err := CheckProposal(c.rules, c.typ, c.recon)
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("rules %d, %s, reconfirms %q: %v", c.rules, c.typ, c.recon, err)
		}
	}

	st := state.New()
	st.Rules = 3
	b := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	code, msg := apiCall(t, b, "POST", "/propose", map[string]any{"type": "role.grant",
		"value": `{"role":"reviewer","member":"bob"}`, "rationale": "bob reviews well"})
	if code != http.StatusBadRequest || !strings.Contains(msg, "rules-4 change type") {
		t.Fatalf("a role grant on rules 3: %d %q", code, msg)
	}
	st.Rules = 4
	st.Proposals["p-1"] = &state.Proposal{ID: "p-1", Type: "goal.set", Value: "x", Status: "applied", Rule: "majority"}
	for pid, want := range map[string]string{"p-1": "p-1 is applied; only a conflicted proposal is re-confirmed",
		"p-9": `no proposal "p-9"`} {
		code, msg = apiCall(t, b, "POST", "/propose", map[string]any{"reconfirms": pid, "rationale": "still wanted"})
		if code != http.StatusBadRequest || !strings.Contains(msg, want) {
			t.Errorf("re-confirming %s: %d %q", pid, code, msg)
		}
	}
	if typ, value, err := b.reconfirmChangeLocked("p-1", "", ""); err == nil || typ != "" || value != "" {
		t.Fatalf("an applied proposal gave a re-confirm %q %q", typ, value)
	}
	st.Proposals["p-1"].Status = "conflicted"
	if typ, value, err := b.reconfirmChangeLocked("p-1", "", ""); err != nil || typ != "goal.set" || value != "x" {
		t.Fatalf("a re-confirm takes the conflicted proposal's change: %q %q %v", typ, value, err)
	}
}

// TestContestRefusals checks the reasons the bridge gives before an objection is sent: it needs a reason, rules 4, a
// lazy proposal or a voter grant still open to objection, and a seat in its electorate, once.
func TestContestRefusals(t *testing.T) {
	st := state.New()
	st.Rules = 4
	b := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	lazy := func(id, status string, electorate ...string) *state.Proposal {
		p := &state.Proposal{ID: id, Type: "role.grant", Status: status, Rule: "lazy", Electorate: electorate}
		st.Proposals[id] = p
		return p
	}
	lazy("p-ok", "provisional", "alice", "carol")
	lazy("p-open", "open", "alice")
	lazy("p-applied", "applied", "alice")
	lazy("p-out", "open", "carol")
	lazy("p-twice", "open", "alice").Objections = []string{"alice"}
	st.Proposals["p-maj"] = &state.Proposal{ID: "p-maj", Type: "goal.set", Status: "open", Rule: "majority",
		Electorate: []string{"alice"}}
	st.Proposals["p-voter"] = &state.Proposal{ID: "p-voter", Type: "role.grant", Status: "open", Rule: "voter",
		Electorate: []string{"alice"}}
	st.Proposals["p-old"] = &state.Proposal{ID: "p-old", Type: "goal.set", Status: "open", Electorate: []string{"alice"}}
	for pid, want := range map[string]string{
		"p-ok": "", "p-open": "", "p-voter": "",
		"p-applied": "p-applied is applied: it takes no objection now",
		"p-out":     "you aren't in p-out's electorate",
		"p-twice":   "you already objected to p-twice",
		"p-maj":     "p-maj is a majority vote, not a lazy change or a voter grant: vote no on it instead",
		"p-old":     "p-old isn't a rules-4 proposal",
	} {
		err := b.contestRefusalLocked(st.Proposals[pid])
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", pid, err, want)
		}
	}
	for body, want := range map[string]map[string]any{
		"an objection needs a reason": {"proposal": "p-ok", "reason": " "},
		`no proposal "p-9"`:           {"proposal": "p-9", "reason": "no"},
		"vote no on it instead":       {"proposal": "p-maj", "reason": "no"},
	} {
		if code, msg := apiCall(t, b, "POST", "/contest", want); code != http.StatusBadRequest ||
			!strings.Contains(msg, body) {
			t.Errorf("/contest %v: %d %q", want, code, msg)
		}
	}
	st.Rules = 3
	if err := b.contestRefusalLocked(st.Proposals["p-ok"]); err == nil || !strings.Contains(err.Error(), "rules 4") {
		t.Fatalf("an objection on rules 3: %v", err)
	}
}
