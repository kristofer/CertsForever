package store

import (
	"context"
	"testing"
	"time"
)

// issueReqs returns n valid issue requests for course "java".
func issueReqs(n int) []IssueRequest {
	out := make([]IssueRequest, n)
	for i := range out {
		out[i] = IssueRequest{Email: "g" + string(rune('a'+i)) + "@example.com", FullName: "Grad " + string(rune('A'+i)),
			CourseSlug: "java", Cohort: "J1", CompletedOn: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)}
	}
	return out
}

func TestIssueSpanCountsRows(t *testing.T) {
	spans, _ := telemetry(t)
	s, _ := openTest(t)
	sc, _ := seedScoped(t, s)
	if _, err := s.IssueAndNotify(context.Background(), sc, issueReqs(3), nil); err != nil {
		t.Fatal(err)
	}
	for _, sp := range spans.Ended() {
		if sp.Name() != "issue certificates" {
			continue
		}
		for _, kv := range sp.Attributes() {
			if kv.Key == "issue.rows" && kv.Value.AsInt64() == 3 {
				return
			}
		}
	}
	t.Fatal(`no "issue certificates" span with issue.rows=3`)
}

func TestOutboxStats(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if n, oldest, err := s.OutboxStats(ctx); err != nil || n != 0 || oldest != nil {
		t.Fatalf("empty: %d %v %v", n, oldest, err)
	}
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	restore := SetClockForTest(func() time.Time { return base })
	first, _, _ := s.Enqueue(ctx, Scope{}, mail("ada@example.com"))
	SetClockForTest(func() time.Time { return base.Add(time.Minute) })
	s.Enqueue(ctx, Scope{}, mail("alan@example.com"))
	restore()

	n, oldest, err := s.OutboxStats(ctx)
	if err != nil || n != 2 || oldest == nil || !oldest.Equal(base) {
		t.Fatalf("two queued: %d %v %v; want 2, %v", n, oldest, err, base)
	}
	if err := s.MarkEmailSent(ctx, first); err != nil {
		t.Fatal(err)
	}
	n, oldest, _ = s.OutboxStats(ctx)
	if n != 1 || oldest == nil || !oldest.Equal(base.Add(time.Minute)) {
		t.Fatalf("after one sent: %d %v; want 1, %v", n, oldest, base.Add(time.Minute))
	}
}
