package store

import (
	"context"
	"regexp"
	"testing"

	"certsforever/internal/obs"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var traceParentRE = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-01$`)

func TestEnqueueStoresRequestIDAndTraceParent(t *testing.T) {
	s, _ := openTest(t)
	tp := sdktrace.NewTracerProvider()
	ctx, span := tp.Tracer("t").Start(obs.WithRequestID(context.Background(), "r1"), "op")
	defer span.End()
	if _, _, err := s.Enqueue(ctx, Scope{}, mail("ada@example.com")); err != nil {
		t.Fatal(err)
	}
	it, err := s.ClaimNextEmail(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if it.RequestID != "r1" {
		t.Errorf("RequestID = %q, want r1", it.RequestID)
	}
	if !traceParentRE.MatchString(it.TraceParent) {
		t.Errorf("TraceParent = %q, want W3C traceparent", it.TraceParent)
	}
}

func TestEnqueueWithoutRequestContext(t *testing.T) {
	s, _ := openTest(t)
	if _, _, err := s.Enqueue(context.Background(), Scope{}, mail("ada@example.com")); err != nil {
		t.Fatal(err)
	}
	it, err := s.ClaimNextEmail(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if it.RequestID != "" || it.TraceParent != "" {
		t.Errorf("got RequestID %q TraceParent %q, want both empty", it.RequestID, it.TraceParent)
	}
}
