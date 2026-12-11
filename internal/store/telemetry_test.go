package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// telemetry installs in-memory global providers for one test. Open the
// store after calling it: instrumentation binds the globals at Open.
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

// poolMetric returns, per pool name, the int64 value of the named metric
// (summed over its other attributes).
func poolMetric(t *testing.T, reader *sdkmetric.ManualReader, name string) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	add := func(set attribute.Set, v int64) {
		pool, _ := set.Value("db.client.connection.pool.name")
		out[pool.AsString()] += v
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					add(p.Attributes, p.Value)
				}
			case metricdata.Gauge[int64]:
				for _, p := range d.DataPoints {
					add(p.Attributes, p.Value)
				}
			}
		}
	}
	return out
}

func TestQuerySpansAreChildren(t *testing.T) {
	spans, _ := telemetry(t)
	s, _ := openTest(t)
	ctx, parent := otel.Tracer("t").Start(context.Background(), "parent")
	if _, err := s.Health(ctx); err != nil {
		t.Fatal(err)
	}
	parent.End()
	var children int
	var sawQuery bool
	for _, sp := range spans.Ended() {
		if sp.Parent().SpanID() != parent.SpanContext().SpanID() {
			continue
		}
		children++
		for _, kv := range sp.Attributes() {
			if (kv.Key == "db.query.text" || kv.Key == "db.statement") && strings.Contains(kv.Value.AsString(), "schema_migrations") {
				sawQuery = true
			}
		}
	}
	if children < 2 || !sawQuery {
		t.Fatalf("children=%d sawQuery=%v; want ≥2 child spans, one with the schema_migrations query", children, sawQuery)
	}
}

func TestPoolMetricsPerPool(t *testing.T) {
	_, reader := telemetry(t)
	openTest(t)
	got := poolMetric(t, reader, "db.sql.connection.max_open")
	if got["writer"] != 1 || got["reader"] != 8 {
		t.Fatalf("max_open by pool = %v; want writer 1, reader 8", got)
	}
}

func TestWriterWaitIsCounted(t *testing.T) {
	_, reader := telemetry(t)
	s, _ := openTest(t)
	tx, err := s.wdb.BeginTx(context.Background(), nil) // holds the only writer
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := s.wdb.ExecContext(ctx, `PRAGMA optimize`); err == nil {
		t.Fatal("second writer got a connection while the first held it")
	}
	if got := poolMetric(t, reader, "db.sql.connection.wait"); got["writer"] < 1 {
		t.Fatalf("writer wait count = %v, want ≥1", got)
	}
}
