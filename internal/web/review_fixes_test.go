package web

import (
	"net/http"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// Requests on a client's custom domain must be named by route like any
// other: hostRouter hands the mux a copy of the request.
func TestCustomDomainRouteOnSpanMetricAndLog(t *testing.T) {
	spans, reader := telemetry(t)
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	f := domainSetup(t, h)
	resp, _ := h.onHost("certs.zcw.example", "GET", "/c/"+f.zcwCert, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("custom-domain page: %d", resp.StatusCode)
	}
	named := false
	for _, s := range spans.Ended() {
		named = named || s.Name() == "GET /c/{id}"
	}
	if !named {
		t.Error("custom-domain span not named GET /c/{id}")
	}
	routed := false
	for _, p := range durationPoints(t, reader) {
		if r, _ := attr(p.Attributes, "http.route"); r == "/c/{id}" {
			routed = true
		}
	}
	if !routed {
		t.Error("custom-domain request has no http.route on the duration metric")
	}
	for _, l := range logs.lines(t) {
		if l["msg"] == "http" && l["path"] == "/c/"+f.zcwCert && l["route"] != "/c/{id}" {
			t.Errorf("custom-domain log route = %v, want /c/{id}", l["route"])
		}
	}
}

// A client on the internet must not choose our trace IDs or switch off
// sampling with a traceparent header.
func TestIncomingTraceparentIsNotTrusted(t *testing.T) {
	spans, _ := telemetry(t)
	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prev) })
	h := newHarness(t)
	const foreign = "4bf92f3577b34da6a3ce929d0e0e4736"
	req, _ := http.NewRequest("GET", h.srv.URL+"/verify", nil)
	req.Header.Set("traceparent", "00-"+foreign+"-00f067aa0ba902b7-01")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(spans.Ended()) == 0 {
		t.Fatal("no spans recorded")
	}
	for _, s := range spans.Ended() {
		if s.SpanContext().TraceID().String() == foreign {
			t.Fatalf("span %q adopted the caller's trace ID", s.Name())
		}
	}
}
