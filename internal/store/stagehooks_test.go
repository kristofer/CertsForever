package store

import (
	"context"
	"testing"

	"certsforever/internal/stagehooks"
)

func TestIssueCallsImportRowPerRow(t *testing.T) {
	s, _ := openTest(t)
	sc, _ := seedScoped(t, s)
	var rows []int
	defer stagehooks.Set(stagehooks.Hooks{ImportRow: func(_ context.Context, i int) { rows = append(rows, i) }})()
	if _, err := s.IssueAndNotify(context.Background(), sc, issueReqs(5), nil); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || rows[0] != 0 || rows[4] != 4 {
		t.Fatalf("ImportRow calls = %v, want rows 0..4", rows)
	}
}
