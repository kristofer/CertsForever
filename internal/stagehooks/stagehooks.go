// Package stagehooks holds the points where Scaena, the on-call training
// platform that runs copies of this app, can inject faults.
//
// Every hook is a no-op here. Implementations live only in Scaena's private
// scenario repository, as files with the "scaena" build tag that call Set
// from their init function; they are added to the build context when a
// training copy is built and never exist in this repository. Nothing in
// this repository may call Set outside tests.
package stagehooks

import (
	"context"
	"database/sql"
	"sync/atomic"
)

// Hooks are the injection points. A nil field is a no-op.
type Hooks struct {
	// ImportRow runs inside the issuing transaction before each row.
	ImportRow func(ctx context.Context, row int)
	// ReaderPool receives the store's reader pool once, when the store
	// opens.
	ReaderPool func(db *sql.DB)
}

// current holds the active hooks; nil means none.
var current atomic.Pointer[Hooks]

// Set installs h as the active hooks.
//
// Parameters: h is the set of hooks to use. Returns a function that
// restores the hooks active before this call.
func Set(h Hooks) (restore func()) {
	prev := current.Swap(&h)
	return func() { current.Store(prev) }
}

// ImportRow runs the ImportRow hook, if one is installed.
//
// Parameters: ctx is the issuing request's context; row is the 0-based row
// index in the import.
func ImportRow(ctx context.Context, row int) {
	if h := current.Load(); h != nil && h.ImportRow != nil {
		h.ImportRow(ctx, row)
	}
}

// ReaderPool runs the ReaderPool hook, if one is installed.
//
// Parameters: db is the store's pool of reader connections.
func ReaderPool(db *sql.DB) {
	if h := current.Load(); h != nil && h.ReaderPool != nil {
		h.ReaderPool(db)
	}
}
