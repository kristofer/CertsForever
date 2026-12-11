package obs

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
)

// attrOf returns the string value of key in r, or "" when absent.
func attrOf(r *resource.Resource, key string) string {
	v, _ := r.Set().Value(attribute.Key(key))
	return v.AsString()
}

func TestStartIsNoOpWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	before := otel.GetTracerProvider()
	shutdown, err := Start(context.Background(), Setup{Version: "v1", Env: "production"})
	if err != nil {
		t.Fatal(err)
	}
	if otel.GetTracerProvider() != before {
		t.Error("tracer provider changed without an endpoint")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

func TestResourceAttributes(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "laurelposts")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=production")
	r, err := newResource(context.Background(), Setup{Version: "v1.2.3", Env: "development"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"service.name": "laurelposts", "service.version": "v1.2.3",
		"deployment.environment.name": "production"}
	for k, v := range want {
		if got := attrOf(r, k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestResourceDefaults(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	r, err := newResource(context.Background(), Setup{Version: "v1", Env: "development"})
	if err != nil {
		t.Fatal(err)
	}
	if got := attrOf(r, "service.name"); got != "certsforever" {
		t.Errorf("service.name = %q, want certsforever", got)
	}
	if got := attrOf(r, "deployment.environment.name"); got != "development" {
		t.Errorf("deployment.environment.name = %q, want development", got)
	}
}

func TestShutdownBoundedWhenCollectorDown(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	shutdown, err := Start(context.Background(), Setup{Version: "v1", Env: "production"})
	if err != nil {
		t.Fatal(err)
	}
	_, span := otel.Tracer("t").Start(context.Background(), "op")
	span.End()
	c, _ := otel.Meter("t").Int64Counter("c")
	c.Add(context.Background(), 1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	_ = shutdown(ctx) // an export error is expected; only the time matters
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("shutdown took %v, want ≤3s", d)
	}
}
