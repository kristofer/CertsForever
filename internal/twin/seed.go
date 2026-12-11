// Package twin builds what a Scaena training copy ("twin") of the app needs
// beyond the app itself: deterministic seed data and synthetic traffic.
package twin

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"time"

	"certsforever/internal/store"
)

// SeedSpec sizes the seed data. The defaults (DefaultSeedSpec) follow the
// Scaena spec: about 40 programs, 300 courses and 60,000 certificates.
type SeedSpec struct {
	Programs, Courses, Certificates int
	RandSeed                        int64
}

// DefaultSeedSpec is the size of a twin's seed data.
var DefaultSeedSpec = SeedSpec{Programs: 40, Courses: 300, Certificates: 60000, RandSeed: 1}

// seedBatch is the most certificates issued in one transaction.
const seedBatch = 500

// seedAnchor is the fixed "today" for seed dates, so seeds are repeatable.
var seedAnchor = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

var (
	firstNames = []string{"Ada", "Alan", "Grace", "Linus", "Margaret", "Dennis", "Barbara", "Ken", "Frances",
		"Edsger", "Radia", "Tim", "Katherine", "John", "Hedy", "Donald", "Shafi", "Leslie", "Annie", "Niklaus"}
	lastNames = []string{"Lovelace", "Turing", "Hopper", "Torvalds", "Hamilton", "Ritchie", "Liskov", "Thompson",
		"Allen", "Dijkstra", "Perlman", "Berners", "Johnson", "Backus", "Lamarr", "Knuth", "Goldwasser",
		"Lamport", "Easley", "Wirth"}
	subjects = []string{"Java", "Python", "Data Engineering", "Cloud Operations", "Web Development",
		"Cybersecurity", "Machine Learning", "DevOps", "Mobile Apps", "Databases"}
	levels = []string{"Foundations", "Practitioner", "Full-Stack", "Advanced", "Capstone"}
)

// Seed fills st with synthetic programs (clients), courses and certificates
// and writes the public certificates' IDs, one per line, to idsOut. The same spec
// always produces the same names, courses and cohorts; certificate IDs and
// claim tokens are random. About 70% of certificates are made public.
//
// Parameters: ctx bounds the work; st is an open, empty store; spec sizes
// the data (Programs ≤ 676); idsOut receives the IDs. Returns an error
// from the store or the writer, or for an invalid spec.
func Seed(ctx context.Context, st *store.Store, spec SeedSpec, idsOut io.Writer) error {
	if spec.Programs < 1 || spec.Programs > 26*26 || spec.Courses < spec.Programs || spec.Certificates < 0 {
		return fmt.Errorf("seed spec %+v: need 1–676 programs and at least one course per program", spec)
	}
	rng := rand.New(rand.NewPCG(uint64(spec.RandSeed), 0))
	scopes := make([]store.Scope, spec.Programs)
	for p := range scopes {
		sc, err := seedProgram(ctx, st, p)
		if err != nil {
			return err
		}
		scopes[p] = sc
	}
	issued := 0
	for c := 0; c < spec.Courses; c++ {
		sc := scopes[c%spec.Programs]
		slug := fmt.Sprintf("c%03d", c+1)
		title := subjects[c%len(subjects)] + " " + levels[(c/len(subjects))%len(levels)]
		if _, err := st.CreateCourse(ctx, sc, store.Course{Slug: slug, Title: title,
			Skills: []string{subjects[c%len(subjects)]}, Hours: 120}); err != nil {
			return fmt.Errorf("course %s: %w", slug, err)
		}
		share := spec.Certificates/spec.Courses + boolInt(c < spec.Certificates%spec.Courses)
		for done := 0; done < share; {
			n := min(seedBatch, share-done)
			reqs := make([]store.IssueRequest, n)
			for i := range reqs {
				reqs[i] = seedRequest(rng, slug, issued+done+i)
			}
			if err := issueBatch(ctx, st, sc, reqs, rng, idsOut); err != nil {
				return fmt.Errorf("course %s: %w", slug, err)
			}
			done += n
		}
		issued += share
	}
	return nil
}

// seedProgram creates program number p (0-based) as a client.
//
// Parameters: ctx bounds the work; st is the store; p is the program index.
// Returns the client's scope, or a store error.
func seedProgram(ctx context.Context, st *store.Store, p int) (store.Scope, error) {
	slug := fmt.Sprintf("prog%02d", p+1)
	name := fmt.Sprintf("%s Academy %d", subjects[p%len(subjects)], p+1)
	prefix := "P" + string(rune('A'+p/26)) + string(rune('A'+p%26))
	if _, err := st.CreateClient(ctx, store.ClientInput{Slug: slug, Name: &name, IDPrefix: &prefix}); err != nil {
		return store.Scope{}, fmt.Errorf("program %s: %w", slug, err)
	}
	return st.Scope(ctx, slug)
}

// seedRequest builds the n-th synthetic graduate for course slug.
//
// Parameters: rng is the seeded source; slug is the course; n is a
// sequence number that keeps emails unique. Returns the request.
func seedRequest(rng *rand.Rand, slug string, n int) store.IssueRequest {
	first, last := firstNames[rng.IntN(len(firstNames))], lastNames[rng.IntN(len(lastNames))]
	completed := seedAnchor.AddDate(0, 0, -rng.IntN(3*365))
	return store.IssueRequest{
		Email:       fmt.Sprintf("%s.%s.%d@example.test", strings.ToLower(first), strings.ToLower(last), n),
		FullName:    first + " " + last,
		CourseSlug:  slug,
		Cohort:      completed.Format("2006-01"),
		CompletedOn: completed,
	}
}

// issueBatch issues reqs, makes about 70% of them public, and writes the
// public ones' IDs to idsOut.
//
// Parameters: ctx bounds the work; st is the store; sc is the program;
// reqs are the graduates; rng picks who is public; idsOut receives IDs.
// Returns a store or write error.
func issueBatch(ctx context.Context, st *store.Store, sc store.Scope, reqs []store.IssueRequest, rng *rand.Rand, idsOut io.Writer) error {
	res, err := st.Issue(ctx, sc, reqs)
	if err != nil {
		return err
	}
	for _, r := range res {
		if r.ClaimToken == "" || rng.Float64() >= 0.7 {
			continue // stays private: not listed, since its page 404s publicly
		}
		if err := st.SetVisibilityByClaimToken(ctx, r.ClaimToken, "public"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(idsOut, r.CertificateID); err != nil {
			return err
		}
	}
	return nil
}

// boolInt returns 1 for true and 0 for false.
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
