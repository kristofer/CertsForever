package stagehooks

import (
	"context"
	"testing"
	"time"
)

func TestHooksAreNoOpsByDefault(t *testing.T) {
	start := time.Now()
	ImportRow(context.Background(), 0)
	if d := time.Since(start); d > time.Millisecond {
		t.Fatalf("default ImportRow took %v", d)
	}
}

func TestSetAndRestore(t *testing.T) {
	calls := 0
	restore := Set(Hooks{ImportRow: func(context.Context, int) { calls++ }})
	ImportRow(context.Background(), 0)
	ImportRow(context.Background(), 1)
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	restore()
	ImportRow(context.Background(), 2)
	if calls != 2 {
		t.Fatalf("hook still active after restore: calls = %d", calls)
	}
}

func TestNilFieldStaysNoOp(t *testing.T) {
	defer Set(Hooks{})()
	ImportRow(context.Background(), 0) // must not panic
}

func TestReaderPoolHookNoOp(t *testing.T) {
	defer Set(Hooks{})()
	ReaderPool(nil) // must not panic
}
