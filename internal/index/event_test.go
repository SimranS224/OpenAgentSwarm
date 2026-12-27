package index

import (
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestVerdictEventsSayWhatTheyDecided: under rules 5 a review is sealed and a reveal opens one reviewer's verdict, so
// neither reads as the submission's outcome the way a review under older rules does.
func TestVerdictEventsSayWhatTheyDecided(t *testing.T) {
	tr := &tracked{}
	st := state.New()
	for _, c := range []struct{ kind, raw, want string }{
		{"task.review", `{"task":"t-1","decision":"accept","note":"ok"}`, "accepted a submission"},
		{"task.review", `{"task":"t-1","decision":"send_back","note":"no"}`, "sent a submission back"},
		{"task.review", `{"task":"t-1","commitment":"00"}`, "gave a sealed verdict"},
		{"task.reveal", `{"task":"t-1","decision":"accept","note":"ok","salt":"00"}`, "revealed an accept"},
		{"task.reveal", `{"task":"t-1","decision":"send_back","note":"no","salt":"00"}`, "revealed a send-back"},
	} {
		e, ok := tr.event(st, 7, "e", "m", proto.Action{Kind: c.kind, Raw: []byte(c.raw)})
		if !ok || e.Text != c.want || e.Task != "t-1" {
			t.Errorf("%s %s: %v %+v, want %q", c.kind, c.raw, ok, e, c.want)
		}
	}
}
