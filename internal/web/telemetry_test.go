package web

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// telemetry installs in-memory global tracer and meter providers for one
// test, restoring the previous ones afterwards. Build the harness after
// calling it: instrumentation picks up the globals when the handler is made.
func telemetry(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	prevT, prevM := otel.GetTracerProvider(), otel.GetMeterProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetTracerProvider(prevT); otel.SetMeterProvider(prevM) })
	return spans, reader
}

// durationPoints returns the data points of http.server.request.duration.
func durationPoints(t *testing.T, reader *sdkmetric.ManualReader) []metricdata.HistogramDataPoint[float64] {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "http.server.request.duration" {
				return m.Data.(metricdata.Histogram[float64]).DataPoints
			}
		}
	}
	t.Fatal("no http.server.request.duration metric")
	return nil
}

// attr returns the value of key in set as a string, and whether it exists.
func attr(set attribute.Set, key string) (string, bool) {
	v, ok := set.Value(attribute.Key(key))
	return v.String(), ok
}

func TestRouteOnDurationHistogram(t *testing.T) {
	_, reader := telemetry(t)
	h := newHarness(t)
	h.do("GET", "/c/ZCW-0000000000", "", "", false)
	for _, p := range durationPoints(t, reader) {
		route, _ := attr(p.Attributes, "http.route")
		method, _ := attr(p.Attributes, "http.request.method")
		status, _ := attr(p.Attributes, "http.response.status_code")
		if route == "/c/{id}" && method == "GET" && status == "404" {
			return
		}
	}
	t.Fatalf("no point with http.route=/c/{id}, GET, 404: %+v", durationPoints(t, reader))
}

func TestExemplarOnDurationHistogram(t *testing.T) {
	spans, reader := telemetry(t)
	h := newHarness(t)
	h.do("GET", "/c/ZCW-0000000000", "", "", false)
	traces := map[string]bool{}
	for _, s := range spans.Ended() {
		traces[s.SpanContext().TraceID().String()] = true
	}
	for _, p := range durationPoints(t, reader) {
		for _, e := range p.Exemplars {
			if traces[strings.ToLower(hexOf(e.TraceID))] {
				return
			}
		}
	}
	t.Fatal("no exemplar linking the histogram to a recorded trace")
}

// hexOf formats a trace ID byte slice as hex.
func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}

func TestSpanNameUsesRoute(t *testing.T) {
	spans, _ := telemetry(t)
	h := newHarness(t)
	h.do("GET", "/c/ZCW-0000000000", "", "", false)
	for _, s := range spans.Ended() {
		if s.Name() == "GET /c/{id}" {
			return
		}
	}
	var names []string
	for _, s := range spans.Ended() {
		names = append(names, s.Name())
	}
	t.Fatalf("no span named GET /c/{id}; got %v", names)
}

func TestNoTokenInSpans(t *testing.T) {
	spans, _ := telemetry(t)
	h := newHarness(t)
	h.do("GET", "/claim/secret-token", "", "", false)
	h.do("GET", "/login/secret-token", "", "", false)
	if len(spans.Ended()) == 0 {
		t.Fatal("no spans recorded")
	}
	for _, s := range spans.Ended() {
		if strings.Contains(s.Name(), "secret-token") {
			t.Errorf("span name leaks token: %q", s.Name())
		}
		for _, kv := range s.Attributes() {
			if strings.Contains(kv.Value.String(), "secret-token") {
				t.Errorf("attribute %s leaks token: %q", kv.Key, kv.Value.String())
			}
		}
	}
}

func TestUnmatchedRouteHasNoRouteAttribute(t *testing.T) {
	_, reader := telemetry(t)
	h := newHarness(t)
	h.do("GET", "/no-such-page/abc", "", "", false)
	for _, p := range durationPoints(t, reader) {
		if route, ok := attr(p.Attributes, "http.route"); ok && strings.Contains(route, "no-such-page") {
			t.Fatalf("unmatched path became a route label: %q", route)
		}
	}
}
