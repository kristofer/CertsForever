package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// decode parses the single JSON log line in buf.
func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", buf.String(), err)
	}
	return got
}

func TestLogHandlerAddsRequestAndTraceIDs(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewLogHandler(slog.NewJSONHandler(&buf, nil), "v1.2.3"))
	tp := sdktrace.NewTracerProvider()
	ctx, span := tp.Tracer("t").Start(WithRequestID(context.Background(), "01JEX4N7Q2"), "op")
	log.ErrorContext(ctx, "send email")
	span.End()

	got := decode(t, &buf)
	want := map[string]any{
		"level": "ERROR", "msg": "send email", "request_id": "01JEX4N7Q2", "version": "v1.2.3",
		"trace_id": span.SpanContext().TraceID().String(),
		"span_id":  span.SpanContext().SpanID().String(),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestLogHandlerOmitsIDsOutsideRequests(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewLogHandler(slog.NewJSONHandler(&buf, nil), "v1"))
	log.Info("starting")
	got := decode(t, &buf)
	for _, k := range []string{"request_id", "trace_id", "span_id"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s present outside a request: %v", k, got[k])
		}
	}
	if got["version"] != "v1" {
		t.Errorf("version = %v, want v1", got["version"])
	}
}

func TestLogHandlerKeepsIDsThroughWithAndWithGroup(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewLogHandler(slog.NewJSONHandler(&buf, nil), "v1"))
	ctx := WithRequestID(context.Background(), "r1")
	log.With("email_id", 7).WithGroup("g").InfoContext(ctx, "x", "k", 1)
	got := decode(t, &buf)
	if got["request_id"] != "r1" {
		t.Errorf("request_id = %v, want r1 (line %s)", got["request_id"], buf.String())
	}
	if got["email_id"] != float64(7) {
		t.Errorf("email_id = %v, want 7", got["email_id"])
	}
}

func TestRequestIDEmptyWhenAbsent(t *testing.T) {
	if id := RequestID(context.Background()); id != "" {
		t.Errorf("RequestID = %q, want empty", id)
	}
}
