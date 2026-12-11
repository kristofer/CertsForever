package obs

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	prometheusbridge "go.opentelemetry.io/contrib/bridges/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// metricInterval is how often metrics are exported.
const metricInterval = 15 * time.Second

// Setup describes the running build for OpenTelemetry's resource.
type Setup struct {
	Version string // service.version
	Env     string // deployment.environment.name unless OTEL_RESOURCE_ATTRIBUTES sets it
}

// Start installs global OpenTelemetry tracer and meter providers that
// export over OTLP/HTTP, when OTEL_EXPORTER_OTLP_ENDPOINT is set. Without
// it, Start installs nothing, so the app runs exactly as before. Runtime
// metrics come from Prometheus' Go and process collectors through a bridge,
// so they keep the names go_goroutines and process_* that the course uses.
//
// Parameters: ctx bounds exporter setup; s describes the build. Returns a
// shutdown function that flushes and stops the providers (honouring its
// context's deadline), and an error if an exporter or the resource can't
// be built.
func Start(ctx context.Context, s Setup) (shutdown func(context.Context) error, err error) {
	if strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" {
		return func(context.Context) error { return nil }, nil
	}
	res, err := newResource(ctx, s)
	if err != nil {
		return nil, err
	}
	traceExp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	metricExp, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExp), sdktrace.WithResource(res))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp,
			sdkmetric.WithInterval(metricInterval),
			sdkmetric.WithProducer(prometheusbridge.NewMetricProducer(prometheusbridge.WithGatherer(reg))))))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}

// newResource builds the resource describing this process: service.name
// (default "certsforever", overridden by OTEL_SERVICE_NAME),
// service.version, and deployment.environment.name (s.Env, overridden by
// OTEL_RESOURCE_ATTRIBUTES).
//
// Parameters: ctx bounds detection; s describes the build. Returns the
// resource, or an error from a detector.
func newResource(ctx context.Context, s Setup) (*resource.Resource, error) {
	return resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithAttributes(
			attribute.String("service.name", "certsforever"),
			attribute.String("service.version", s.Version),
			attribute.String("deployment.environment.name", s.Env),
		),
		resource.WithFromEnv(), // later options win: env overrides the defaults above
	)
}
