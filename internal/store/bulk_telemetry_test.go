package store

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
)

// A bulk import must not emit one span per SQL statement: thousands of
// rows would overflow the span queue and lose the spans that matter.
func TestIssueDoesNotTraceEachStatement(t *testing.T) {
	spans, _ := telemetry(t)
	s, _ := openTest(t)
	sc, _ := seedScoped(t, s)
	ctx, parent := otel.Tracer("t").Start(context.Background(), "request")
	if _, err := s.IssueAndNotify(ctx, sc, issueReqs(20), nil); err != nil {
		t.Fatal(err)
	}
	parent.End()
	sqlSpans, sawIssue := 0, false
	for _, sp := range spans.Ended() {
		if sp.SpanContext().TraceID() != parent.SpanContext().TraceID() {
			continue
		}
		if strings.HasPrefix(sp.Name(), "sql.") {
			sqlSpans++
		}
		sawIssue = sawIssue || sp.Name() == "issue certificates"
	}
	if !sawIssue || sqlSpans > 3 {
		t.Fatalf("issue span: %v, SQL spans: %d; want the issue span and at most 3 SQL spans for 20 rows", sawIssue, sqlSpans)
	}
}

func TestNoRowsSpans(t *testing.T) {
	spans, _ := telemetry(t)
	s, _ := openTest(t)
	if _, err := s.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, sp := range spans.Ended() {
		if sp.Name() == "sql.rows" {
			t.Fatal("sql.rows spans are recorded; they double the span count for no insight")
		}
	}
}

// Background work (the outbox poll, metric collection, chores) must not
// turn every statement into its own one-span trace.
func TestNoSQLSpansWithoutParent(t *testing.T) {
	spans, _ := telemetry(t)
	s, _ := openTest(t)
	before := len(spans.Ended())
	if _, _, err := s.OutboxStats(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, sp := range spans.Ended()[before:] {
		if strings.HasPrefix(sp.Name(), "sql.") {
			t.Fatalf("background statement produced root span %q", sp.Name())
		}
	}
}
