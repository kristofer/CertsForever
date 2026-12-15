package twin

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Profile is a traffic shape. Zero rates send nothing.
type Profile struct {
	Name       string
	VerifyRPS  float64       // /verify?id= lookups per second
	PageRPS    float64       // certificate page views per second
	ImportRows int           // >0: one cohort import of this many rows when the profile starts
	ClickRPS   float64       // claim-link clicks per second after the import
	ClickFor   time.Duration // how long graduates keep clicking
	PublishRPS float64       // after the import: graduates per second who make their certificate public
}

// Profiles are the built-in traffic shapes. The 4,000-row graduation
// import comes from scenario S1; the rates are starting values to tune in
// the dry session. Baseline's small import supplies the claim links its
// graduates publish from.
var Profiles = map[string]Profile{
	"off":        {Name: "off"},
	"light":      {Name: "light", VerifyRPS: 0.5, PageRPS: 1}, // staging
	"baseline":   {Name: "baseline", VerifyRPS: 2, PageRPS: 5, ImportRows: 200, PublishRPS: 0.2},
	"graduation": {Name: "graduation", VerifyRPS: 2, PageRPS: 5, ImportRows: 4000, ClickRPS: 3, ClickFor: time.Hour},
}

// importRetry is how long the program admin waits before uploading a
// failed cohort import again.
var importRetry = 60 * time.Second

// maxInFlight bounds concurrent requests, so a hung app can't make the
// generator grow without limit.
const maxInFlight = 200

// requestTimeout is how long one synthetic user waits for a response.
const requestTimeout = 30 * time.Second

// Generator sends synthetic traffic to one twin. Profiles can be changed
// while it runs, through SetProfile or ControlHandler.
type Generator struct {
	Profiles map[string]Profile // copy of the built-in profiles; tests may adjust

	base, adminToken, program, course string
	ids                               []string
	client                            *http.Client
	inFlight                          chan struct{}

	mu      sync.Mutex
	current Profile
	changed chan struct{} // closed when the profile changes
}

// NewGenerator returns a generator with profile "off".
//
// Parameters: base is the app's origin (http://host:port); ids are
// existing certificate IDs to look up; adminToken authorises imports;
// program and course name where cohort imports go. Returns the
// generator.
func NewGenerator(base string, ids []string, adminToken, program, course string) *Generator {
	profiles := make(map[string]Profile, len(Profiles))
	for k, v := range Profiles {
		profiles[k] = v
	}
	return &Generator{
		Profiles: profiles, base: strings.TrimRight(base, "/"), ids: ids, adminToken: adminToken,
		program: program, course: course, inFlight: make(chan struct{}, maxInFlight),
		client: &http.Client{Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		current: profiles["off"], changed: make(chan struct{}),
	}
}

// SetProfile switches to the named profile.
//
// Parameters: name is a key of g.Profiles. Returns an error for an unknown
// name, leaving the current profile unchanged.
func (g *Generator) SetProfile(name string) error {
	p, ok := g.Profiles[name]
	if !ok {
		return fmt.Errorf("unknown traffic profile %q", name)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.current = p
	close(g.changed)
	g.changed = make(chan struct{})
	return nil
}

// Profile returns the current profile's name.
func (g *Generator) Profile() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.current.Name
}

// Run sends traffic for the current profile, restarting whenever the
// profile changes, until ctx is cancelled.
//
// Parameters: ctx ends the run.
func (g *Generator) Run(ctx context.Context) {
	for ctx.Err() == nil {
		g.mu.Lock()
		p, changed := g.current, g.changed
		g.mu.Unlock()
		pctx, cancel := context.WithCancel(ctx)
		go func() {
			select {
			case <-changed:
			case <-pctx.Done():
			}
			cancel()
		}()
		g.runProfile(pctx, p)
		<-pctx.Done()
		cancel()
	}
}

// runProfile runs every stream of p until ctx ends.
//
// Parameters: ctx ends the profile; p is the shape to send.
func (g *Generator) runProfile(ctx context.Context, p Profile) {
	var wg sync.WaitGroup
	start := func(rps float64, until time.Time, visit func(context.Context)) {
		wg.Add(1)
		go func() { defer wg.Done(); g.stream(ctx, rps, until, visit) }()
	}
	if p.VerifyRPS > 0 && len(g.ids) > 0 {
		start(p.VerifyRPS, time.Time{}, func(ctx context.Context) { g.get(ctx, g.verifyPath()) })
	}
	if p.PageRPS > 0 && len(g.ids) > 0 {
		start(p.PageRPS, time.Time{}, func(ctx context.Context) { g.get(ctx, "/c/"+g.randomID()) })
	}
	if p.ImportRows > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claims := g.importCohort(ctx, p.ImportRows)
			if len(claims) == 0 {
				return
			}
			claim := func() string { return claims[rand.IntN(len(claims))] }
			if p.ClickRPS > 0 {
				g.stream(ctx, p.ClickRPS, time.Now().Add(p.ClickFor), func(ctx context.Context) { g.get(ctx, claim()) })
			}
			if p.PublishRPS > 0 {
				g.stream(ctx, p.PublishRPS, time.Time{}, func(ctx context.Context) { g.publish(ctx, claim()) })
			}
		}()
	}
	wg.Wait()
}

// stream starts a visit rps times a second until ctx ends or until
// passes (zero means no end). Each visit runs in its own goroutine,
// bounded by maxInFlight, so a slow app doesn't slow the arrival rate.
//
// Parameters: ctx ends the stream; rps is the rate; until is the end time
// or zero; visit makes one synthetic user's requests.
func (g *Generator) stream(ctx context.Context, rps float64, until time.Time, visit func(context.Context)) {
	tick := time.NewTicker(time.Duration(float64(time.Second) / rps))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if !until.IsZero() && now.After(until) {
				return
			}
			select {
			case g.inFlight <- struct{}{}:
				go func() { defer func() { <-g.inFlight }(); visit(ctx) }()
			default: // saturated: this synthetic user gives up
			}
		}
	}
}

// get requests path and discards the response.
//
// Parameters: ctx bounds the request; path is relative to the app origin.
func (g *Generator) get(ctx context.Context, path string) {
	req, err := http.NewRequestWithContext(ctx, "GET", g.base+path, nil)
	if err != nil {
		return
	}
	g.send(req)
}

// publish is one graduate opening their claim page and making the
// certificate public.
//
// Parameters: ctx bounds both requests; path is the claim link's path.
func (g *Generator) publish(ctx context.Context, path string) {
	g.get(ctx, path)
	form := url.Values{"visibility": {"public"}}
	req, err := http.NewRequestWithContext(ctx, "POST", g.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	g.send(req)
}

// send makes one synthetic user's request and discards the response.
//
// Parameters: req is the request.
func (g *Generator) send(req *http.Request) {
	req.Header.Set("User-Agent", "laurelposts-traffic/1")
	resp, err := g.client.Do(req)
	if err != nil {
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}

// verifyPath returns a /verify lookup; about 5% use a malformed ID so the
// app sees some 4xx-style traffic.
func (g *Generator) verifyPath() string {
	id := g.randomID()
	if rand.Float64() < 0.05 {
		id = "not-an-id-" + id[:3]
	}
	return "/verify?id=" + url.QueryEscape(id)
}

// randomID returns one of the known certificate IDs.
func (g *Generator) randomID() string { return g.ids[rand.IntN(len(g.ids))] }

// importCohort uploads a cohort as a program admin would, uploading it
// again every importRetry after a failure until one succeeds, ctx ends
// (the profile changed) or maxImportAttempts is reached.
//
// Parameters: ctx bounds the attempts; rows is the cohort size. Returns
// the claim-link paths from the successful upload (empty if none
// succeeded).
func (g *Generator) importCohort(ctx context.Context, rows int) []string {
	for attempt := 1; attempt <= maxImportAttempts; attempt++ {
		paths, status, ok := g.importOnce(ctx, rows)
		if ok {
			return paths
		}
		slog.InfoContext(ctx, "cohort import failed; retrying", "attempt", attempt, "status", status)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(importRetry):
		}
	}
	return nil
}

// maxImportAttempts bounds the admin's retries of one import.
const maxImportAttempts = 1000

// importOnce uploads one cohort of rows new synthetic graduates with
// notify=true, as a program admin's spreadsheet import would.
//
// Parameters: ctx bounds the request; rows is the cohort size. Returns the
// claim-link paths from the response, the HTTP status (0 for a transport
// error), and whether the upload succeeded.
func (g *Generator) importOnce(ctx context.Context, rows int) ([]string, int, bool) {
	var csv bytes.Buffer
	csv.WriteString("email,full_name,course,cohort,completed_on\n")
	nonce, today := time.Now().UnixNano(), time.Now().UTC().Format("2006-01-02")
	for i := 0; i < rows; i++ {
		first, last := firstNames[rand.IntN(len(firstNames))], lastNames[rand.IntN(len(lastNames))]
		fmt.Fprintf(&csv, "%s.%s.%d.%d@example.test,%s %s,%s,Graduation %s,%s\n",
			strings.ToLower(first), strings.ToLower(last), nonce, i, first, last, g.course, today, today)
	}
	req, err := http.NewRequestWithContext(ctx, "POST",
		g.base+"/admin/api/clients/"+url.PathEscape(g.program)+"/import?notify=true", &csv)
	if err != nil {
		return nil, 0, false
	}
	req.Header.Set("Content-Type", "text/csv")
	req.Header.Set("Authorization", "Bearer "+g.adminToken)
	req.Header.Set("User-Agent", "laurelposts-traffic/1")
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return nil, 0, false
	}
	defer resp.Body.Close()
	var issued []struct {
		ClaimURL string `json:"claim_url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&issued) != nil {
		return nil, resp.StatusCode, false
	}
	var paths []string
	for _, it := range issued {
		if u, err := url.Parse(it.ClaimURL); err == nil && u.Path != "" {
			paths = append(paths, u.Path)
		}
	}
	return paths, resp.StatusCode, true
}

// ControlHandler serves GET /profile ({"name":"baseline"}) and PUT
// /profile with the same body to switch profiles. Every request must carry
// "Authorization: Bearer <token>": the student shell shares the twin's
// network, and must not be able to switch off a load-driven incident.
//
// Parameters: token is the required bearer token; an empty token refuses
// every request. Returns the handler. A missing or wrong token gets 401;
// an unknown profile name gets 400.
func (g *Generator) ControlHandler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"name": g.Profile()})
	})
	mux.HandleFunc("PUT /profile", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Name string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "body must be {\"name\": \"...\"}", http.StatusBadRequest)
			return
		}
		if err := g.SetProfile(body.Name); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"name": g.Profile()})
	})
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if token == "" || subtle.ConstantTimeCompare(got, want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
