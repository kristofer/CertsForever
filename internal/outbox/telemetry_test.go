package outbox

import (
	"context"
	"testing"

	"certsforever/internal/emails"
	"certsforever/internal/obs"
	"certsforever/internal/store"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// telemetry installs in-memory global providers for one test.
func telemetry(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	prevT, prevM, prevP := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetTracerProvider(prevT); otel.SetMeterProvider(prevM); otel.SetTextMapPropagator(prevP) })
	return spans, reader
}

// int64Points returns the data points of the named int64 metric.
func int64Points(t *testing.T, reader *sdkmetric.ManualReader, name string) []metricdata.DataPoint[int64] {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				return d.DataPoints
			case metricdata.Gauge[int64]:
				return d.DataPoints
			}
		}
	}
	return nil
}

func TestDeliverSpanLinksQueuingRequest(t *testing.T) {
	spans, _ := telemetry(t)
	f := setup(t)
	ctx, parent := otel.Tracer("t").Start(obs.WithRequestID(context.Background(), "r1"), "request")
	m, _ := emails.SignIn(f.w.Platform, "ada@example.com", secretLink, 15)
	if _, err := f.q.Send(ctx, store.Scope{}, "sign_in", m, "", ""); err != nil {
		t.Fatal(err)
	}
	parent.End()
	if done, err := f.w.deliverOne(context.Background()); !done || err != nil {
		t.Fatalf("deliverOne: %v %v", done, err)
	}
	for _, sp := range spans.Ended() {
		if sp.Name() != "outbox deliver" {
			continue
		}
		if sp.SpanContext().TraceID() == parent.SpanContext().TraceID() {
			t.Fatal("delivery joined the request's trace; it should start its own and link back")
		}
		for _, l := range sp.Links() {
			if l.SpanContext.SpanID() == parent.SpanContext().SpanID() {
				return
			}
		}
	}
	t.Fatal(`no "outbox deliver" span linking to the queuing request`)
}

func TestQueueGaugesAndDeliveryCounter(t *testing.T) {
	_, reader := telemetry(t)
	f := setup(t)
	reg, err := f.w.registerMetrics()
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Unregister()
	f.queueSignIn(t, "ada@example.com")
	f.queueSignIn(t, "alan@example.com")
	if p := int64Points(t, reader, "outbox.queue.depth"); len(p) != 1 || p[0].Value != 2 {
		t.Fatalf("outbox.queue.depth = %+v, want 2", p)
	}
	if done, err := f.w.deliverOne(context.Background()); !done || err != nil {
		t.Fatalf("deliverOne: %v %v", done, err)
	}
	for _, p := range int64Points(t, reader, "outbox.deliveries") {
		if v, _ := p.Attributes.Value(attribute.Key("outcome")); v.AsString() == "sent" && p.Value == 1 {
			return
		}
	}
	t.Fatalf("no outbox.deliveries{outcome=sent}=1: %+v", int64Points(t, reader, "outbox.deliveries"))
}
