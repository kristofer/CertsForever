package twin

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"certsforever/internal/store"
)

// seedInto seeds a fresh database and returns its path and the IDs output.
func seedInto(t *testing.T, spec SeedSpec) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seed.db")
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var ids bytes.Buffer
	if err := Seed(context.Background(), st, spec, &ids); err != nil {
		t.Fatal(err)
	}
	st.Close()
	return path, ids.String()
}

// query returns the rows of a one-column query against the database at path.
func query(t *testing.T, path, q string) []string {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestSeedCounts(t *testing.T) {
	path, ids := seedInto(t, SeedSpec{Programs: 2, Courses: 3, Certificates: 50, RandSeed: 1})
	for q, want := range map[string]string{
		"SELECT COUNT(*) FROM clients":      "2",
		"SELECT COUNT(*) FROM courses":      "3",
		"SELECT COUNT(*) FROM certificates": "50",
	} {
		if got := query(t, path, q); len(got) != 1 || got[0] != want {
			t.Errorf("%s = %v, want %s", q, got, want)
		}
	}
	if n := len(strings.Fields(ids)); n != 50 {
		t.Errorf("ids lines = %d, want 50", n)
	}
}

func TestSeedIsDeterministic(t *testing.T) {
	spec := SeedSpec{Programs: 2, Courses: 3, Certificates: 50, RandSeed: 1}
	q := `SELECT c.recipient_name || '|' || co.slug || '|' || h.name FROM certificates c
		JOIN courses co ON co.id = c.course_id JOIN cohorts h ON h.id = c.cohort_id`
	a, _ := seedInto(t, spec)
	b, _ := seedInto(t, spec)
	ra, rb := query(t, a, q), query(t, b, q)
	slices.Sort(ra)
	slices.Sort(rb)
	if !slices.Equal(ra, rb) || len(ra) != 50 {
		t.Fatalf("seeds differ or wrong size: %d vs %d rows", len(ra), len(rb))
	}
}

func TestSeedDataIsSynthetic(t *testing.T) {
	path, _ := seedInto(t, SeedSpec{Programs: 2, Courses: 3, Certificates: 50, RandSeed: 1})
	for _, e := range query(t, path, "SELECT email FROM students") {
		if !strings.HasSuffix(e, "@example.test") {
			t.Fatalf("non-synthetic email %q", e)
		}
	}
}

func TestSeedMakesMostPublic(t *testing.T) {
	path, _ := seedInto(t, SeedSpec{Programs: 2, Courses: 3, Certificates: 200, RandSeed: 1})
	got := query(t, path, "SELECT COUNT(*) FROM certificates WHERE visibility = 'public'")
	if len(got) != 1 || got[0] < "100" || got[0] > "180" {
		t.Fatalf("public certificates = %v of 200, want about 70%%", got)
	}
}
