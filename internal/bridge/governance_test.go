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
