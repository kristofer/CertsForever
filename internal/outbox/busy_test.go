package outbox

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"certsforever/internal/stagehooks"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// TestQueueGaugesWhenReadersBusy checks that a reader pool with no free
// connection costs only the queue gauges, briefly: every other metric is
// still collected, and collection doesn't wait on the pool.
func TestQueueGaugesWhenReadersBusy(t *testing.T) {
	_, reader := telemetry(t)
	var pool *sql.DB
	defer stagehooks.Set(stagehooks.Hooks{ReaderPool: func(db *sql.DB) { pool = db }})()
	f := setup(t)
	reg, err := f.w.registerMetrics()
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Unregister()
	countDelivery(context.Background(), "sent")

	var held []*sql.Conn
	for range pool.Stats().MaxOpenConnections {
		c, err := pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()

	start := time.Now()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect with busy readers: %v", err)
	}
	if d := time.Since(start); d > 2*statsTimeout+time.Second {
		t.Fatalf("collect took %v with busy readers", d)
	}
	names := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			names[m.Name] = true
		}
	}
	if !names["outbox.deliveries"] || names["outbox.queue.depth"] {
		t.Fatalf("metrics collected: %v; want outbox.deliveries and no queue depth", names)
	}
}
