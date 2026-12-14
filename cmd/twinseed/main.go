// Command twinseed builds the seed database for a Scaena twin of the app:
// synthetic programs, courses and certificates, plus a file of certificate
// IDs for the traffic generator.
//
//	twinseed -db /seed/certs.db -ids /seed/ids.txt
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"

	"certsforever/internal/store"
	"certsforever/internal/twin"
)

// main parses flags and runs the seed; it exits 1 on any error.
func main() {
	spec := twin.DefaultSeedSpec
	dbPath := flag.String("db", "certs.db", "database to create (must not exist)")
	idsPath := flag.String("ids", "ids.txt", "file to write certificate IDs to")
	flag.IntVar(&spec.Programs, "programs", spec.Programs, "number of programs")
	flag.IntVar(&spec.Courses, "courses", spec.Courses, "number of courses")
	flag.IntVar(&spec.Certificates, "certs", spec.Certificates, "number of certificates")
	flag.Int64Var(&spec.RandSeed, "seed", spec.RandSeed, "random seed")
	flag.Parse()
	if err := run(*dbPath, *idsPath, spec); err != nil {
		fmt.Fprintln(os.Stderr, "twinseed:", err)
		os.Exit(1)
	}
}

// run creates the database at dbPath, seeds it per spec and writes the IDs
// to idsPath.
//
// Parameters: dbPath must not exist yet; idsPath is overwritten; spec sizes
// the data. Returns an error if the database exists or seeding fails.
func run(dbPath, idsPath string, spec twin.SeedSpec) error {
	if _, err := os.Stat(dbPath); err == nil {
		return fmt.Errorf("%s already exists", dbPath)
	}
	st, err := store.OpenWithOptions(context.Background(), dbPath, store.Options{SnapshotDir: "-"})
	if err != nil {
		return err
	}
	defer st.Close()
	f, err := os.Create(idsPath)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	if err := twin.Seed(context.Background(), st, spec, w); err != nil {
		return err
	}
	return w.Flush()
}
