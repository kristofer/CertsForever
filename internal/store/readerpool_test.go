package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"certsforever/internal/stagehooks"
)

func TestReaderPoolHookSeesReaders(t *testing.T) {
	var got *sql.DB
	defer stagehooks.Set(stagehooks.Hooks{ReaderPool: func(db *sql.DB) { got = db }})()
	s, err := OpenWithOptions(context.Background(), filepath.Join(t.TempDir(), "certs.db"), Options{ReadConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got == nil {
		t.Fatal("ReaderPool hook not called")
	}
	if n := got.Stats().MaxOpenConnections; n != 4 {
		t.Fatalf("hook got a pool with max open %d, want the readers (4)", n)
	}
}

func TestReaderStats(t *testing.T) {
	s, _ := openTest(t)
	if n := s.ReaderStats().MaxOpenConnections; n != 8 {
		t.Fatalf("ReaderStats max open = %d, want 8", n)
	}
}
