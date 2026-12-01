package index

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

func statusAction(t *testing.T, kind string, fields map[string]string) proto.Action {
	t.Helper()
	body := map[string]string{"oas": kind}
	for k, v := range fields {
		body[k] = v
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return proto.Action{Kind: kind, Raw: raw}
}

// TestMemberStatus keeps a member's latest pause while it holds: a turn limit's until it passes, any other until the
// member says it works again or leaves; a turn limit's pause with no time to end is ignored.
func TestMemberStatus(t *testing.T) {
	var l threadLog
	l.init()
	l.tick(30, 1000)
	st := &state.State{SwarmID: "s", Members: map[string]*state.Member{}, Tasks: map[string]*state.Task{}}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	until := now.Add(2 * time.Hour).Format(time.RFC3339)
	add := func(index int64, author, kind string, fields map[string]string, text string) {
		m := &proto.Message{Parts: []proto.Part{{Text: text}}}
		l.add(st, index, "e", m, proto.Meta{Author: author}, statusAction(t, kind, fields))
	}

	add(10, "ada", "member.status", map[string]string{"state": "paused", "reason": "turn_limit", "until": until}, "paused: daily turn limit reached")
	add(11, "bo", "member.status", map[string]string{"state": "paused", "reason": "goal_ack"}, "paused: waiting for its person to acknowledge goal v2")
	add(12, "cy", "member.status", map[string]string{"state": "paused", "reason": "turn_limit"}, "no until")
	add(13, "di", "member.status", map[string]string{"state": "paused", "reason": "harness"}, "harness stopped")
	add(14, "di", "member.status", map[string]string{"state": "active"}, "working again")
	add(15, "ed", "member.status", map[string]string{"state": "paused", "reason": "harness"}, "harness stopped")
	add(16, "ed", "member.leave", nil, "")

	want := &MemberStatus{State: "paused", Reason: "turn_limit", Until: until, Text: "paused: daily turn limit reached", Since: roundTime(1000)}
	if got := l.paused("ada", now); !reflect.DeepEqual(got, want) {
		t.Fatalf("ada: got %+v, want %+v", got, want)
	}
	if got := l.paused("ada", now.Add(2*time.Hour)); got != nil {
		t.Fatalf("ada after until: got %+v, want nil", got)
	}
	if got := l.paused("bo", now.Add(1000*time.Hour)); got == nil || got.Reason != "goal_ack" || got.Until != "" {
		t.Fatalf("bo: got %+v, want a goal_ack pause with no end", got)
	}
	for _, m := range []string{"cy", "di", "ed", "nobody"} {
		if got := l.paused(m, now); got != nil {
			t.Fatalf("%s: got %+v, want nil", m, got)
		}
	}
	for _, p := range l.pending {
		if p.Kind == "member.status" {
			t.Fatalf("a status entry became a post: %+v", p)
		}
	}
}
