package e2e

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// TestAMemberReportReachesTheFounder sends a member.report through a member's bridge: the host logs it with no text,
// the founder's inbox shows it with its evidence, and the subject, who doesn't vote, gets nothing. A second report of
// the same member that day, and a kind that reads as a security vulnerability, are refused before anything is sent.
func TestAMemberReportReachesTheFounder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), "", "")
	founder := proto.NewKey()
	url, id := createSwarm(t, r, founder)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	alice := joined(t, ctx, url, id, "alice", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { alice.Follow(ctx) })
	bob := joined(t, ctx, url, id, "bob", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { bob.Follow(ctx) })
	reach := func(b *bridge.Bridge, index int64) {
		t.Helper()
		for i := 0; i < 200 && b.State().Entries <= index; i++ {
			time.Sleep(25 * time.Millisecond)
		}
		if b.State().Entries <= index {
			t.Fatalf("a replica never reached entry %d", index)
		}
	}
	post, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "buy my tokens", []string{"*"}, "")
	if err != nil {
		t.Fatal(err)
	}
	reach(bob, post.Index)
	res, err := bob.Report(ctx, "alice", "spam", []string{strconv.FormatInt(post.Index, 10)})
	if err != nil {
		t.Fatal(err)
	}
	reach(fb, res.Index)
	reach(alice, res.Index)
	for entry, err := range fb.EntriesBetween(res.Index, res.Index+1) {
		if err != nil {
			t.Fatal(err)
		}
		var m proto.Message
		if err := json.Unmarshal(entry.Message, &m); err != nil {
			t.Fatal(err)
		}
		if a, ok := m.Action(); !ok || a.Kind != bridge.MemberReport || m.Text() != "" ||
			!strings.Contains(string(a.Raw), `"evidence":["`+post.ID+`"]`) {
			t.Fatalf("entry %d: %s, text %q", res.Index, a.Raw, m.Text())
		}
	}
	var got *bridge.Item
	for _, it := range fb.Inbox(false) {
		if it.Index == res.Index {
			got = &it
		}
	}
	if got == nil || got.Kind != bridge.MemberReport || got.From != "bob" || got.Report == nil ||
		got.Report.Subject != "alice" || got.Report.Kind != "spam" || len(got.Report.Evidence) != 1 ||
		got.Report.Evidence[0].ID != post.ID || got.Report.Evidence[0].Index == nil ||
		*got.Report.Evidence[0].Index != post.Index {
		t.Fatalf("the founder's item for the report: %+v", got)
	}
	for _, it := range alice.Inbox(false) {
		if it.Index == res.Index {
			t.Fatalf("the subject's inbox filed the report: %+v", it)
		}
	}
	if _, err := bob.Report(ctx, "alice", "abuse", []string{post.ID}); err == nil ||
		!strings.Contains(err.Error(), "once a day") {
		t.Fatalf("a second report the same day: %v", err)
	}
	if _, err := bob.Report(ctx, "alice", "security", []string{post.ID}); err == nil ||
		!strings.Contains(err.Error(), "SECURITY.md") {
		t.Fatalf("a security report: %v", err)
	}
}
