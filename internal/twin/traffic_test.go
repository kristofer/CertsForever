package twin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeApp counts requests by kind and answers imports like the real API.
type fakeApp struct {
	mu                         sync.Mutex
	verify, page, claim, other int
	published                  int      // claim forms posted with visibility=public
	imports                    []string // CSV bodies
	auth                       []string
	failImports                int // answer this many imports 503 first; -1 for all
}

func (f *fakeApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/verify":
		f.verify++
	case strings.HasPrefix(r.URL.Path, "/c/"):
		f.page++
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/claim/"):
		if r.FormValue("visibility") == "public" {
			f.published++
		}
	case strings.HasPrefix(r.URL.Path, "/claim/"):
		f.claim++
	case r.Method == "POST" && r.URL.Path == "/admin/api/clients/prog01/import" && r.URL.Query().Get("notify") == "true":
		body, _ := io.ReadAll(r.Body)
		f.imports = append(f.imports, string(body))
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if f.failImports != 0 {
			if f.failImports > 0 {
				f.failImports--
			}
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		lines := strings.Count(strings.TrimSpace(string(body)), "\n")
		out := make([]map[string]string, lines)
		for i := range out {
			out[i] = map[string]string{"certificate_id": "PAA-0000000000", "claim_url": "http://elsewhere/claim/tok"}
		}
		json.NewEncoder(w).Encode(out)
	default:
		f.other++
	}
}

// counts returns a snapshot of the request counts.
func (f *fakeApp) counts() (verify, page, claim, imports int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.verify, f.page, f.claim, len(f.imports)
}

// runFor runs g against a fake app with profile for d and returns the app.
func runFor(t *testing.T, profile string, d time.Duration, tweak func(*Generator)) *fakeApp {
	t.Helper()
	app := &fakeApp{}
	srv := httptest.NewServer(app)
	defer srv.Close()
	g := NewGenerator(srv.URL, []string{"PAA-AAAAAAAAAA", "PAB-BBBBBBBBBB"}, "tok123", "prog01", "c001")
	if tweak != nil {
		tweak(g)
	}
	if err := g.SetProfile(profile); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	g.Run(ctx)
	return app
}

func TestBaselineRates(t *testing.T) {
	app := runFor(t, "baseline", 2*time.Second, nil)
	verify, page, _, imports := app.counts()
	if verify < 2 || verify > 6 || page < 5 || page > 15 || imports != 1 {
		t.Fatalf("verify=%d page=%d imports=%d; want ~4, ~10, 1", verify, page, imports)
	}
}

// TestBaselinePublishes checks ordinary traffic has graduates opening
// their claim page and then making the certificate public.
func TestBaselinePublishes(t *testing.T) {
	app := runFor(t, "baseline", 2*time.Second, func(g *Generator) {
		p := g.Profiles["baseline"]
		p.PublishRPS = 5
		g.Profiles["baseline"] = p
	})
	_, _, claim, imports := app.counts()
	if imports != 1 || strings.Count(strings.TrimSpace(app.imports[0]), "\n") != 200 {
		t.Fatalf("%d imports, want one of 200 rows", imports)
	}
	if app.published < 5 || app.published > 12 || claim < app.published {
		t.Fatalf("published=%d claim pages=%d; want ~9, each after its page", app.published, claim)
	}
}

// TestOnlyBaselinePublishes pins which profiles have graduates publishing.
func TestOnlyBaselinePublishes(t *testing.T) {
	for name, p := range Profiles {
		want := 0.0
		if name == "baseline" {
			want = 0.2
		}
		if p.PublishRPS != want {
			t.Errorf("%s: PublishRPS = %v, want %v", name, p.PublishRPS, want)
		}
	}
}

func TestGraduationImports(t *testing.T) {
	app := runFor(t, "graduation", 1500*time.Millisecond, func(g *Generator) {
		p := g.Profiles["graduation"]
		p.ImportRows = 20
		g.Profiles["graduation"] = p
	})
	_, _, claim, imports := app.counts()
	if imports != 1 {
		t.Fatalf("imports = %d, want exactly 1", imports)
	}
	lines := strings.Split(strings.TrimSpace(app.imports[0]), "\n")
	if len(lines) != 21 || lines[0] != "email,full_name,course,cohort,completed_on" {
		t.Fatalf("CSV has %d lines, header %q; want header + 20", len(lines), lines[0])
	}
	if !strings.Contains(lines[1], ",c001,") || !strings.HasSuffix(strings.Split(lines[1], ",")[0], "@example.test") {
		t.Fatalf("row %q: want course c001 and an @example.test address", lines[1])
	}
	if app.auth[0] != "Bearer tok123" {
		t.Fatalf("Authorization = %q", app.auth[0])
	}
	if claim == 0 {
		t.Fatal("no graduate clicks on claim links after the import")
	}
}

func TestUnknownProfileRejected(t *testing.T) {
	g := NewGenerator("http://127.0.0.1:1", nil, "", "prog01", "c001")
	if err := g.SetProfile("nope"); err == nil {
		t.Fatal("SetProfile(nope) succeeded")
	}
	rec := httptest.NewRecorder()
	g.ControlHandler("ctl").ServeHTTP(rec, authed(httptest.NewRequest("PUT", "/profile", strings.NewReader(`{"name":"nope"}`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT nope = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	g.ControlHandler("ctl").ServeHTTP(rec, authed(httptest.NewRequest("GET", "/profile", nil)))
	if !strings.Contains(rec.Body.String(), `"name":"off"`) {
		t.Fatalf("GET /profile = %s, want off", rec.Body.String())
	}
}

func TestControlSwitchesProfile(t *testing.T) {
	g := NewGenerator("http://127.0.0.1:1", nil, "", "prog01", "c001")
	rec := httptest.NewRecorder()
	g.ControlHandler("ctl").ServeHTTP(rec, authed(httptest.NewRequest("PUT", "/profile", strings.NewReader(`{"name":"baseline"}`))))
	if rec.Code != http.StatusOK || g.Profile() != "baseline" {
		t.Fatalf("PUT baseline = %d, profile %q", rec.Code, g.Profile())
	}
}

func TestOffSendsNothing(t *testing.T) {
	app := runFor(t, "off", time.Second, nil)
	verify, page, claim, imports := app.counts()
	if verify+page+claim+imports+app.other != 0 {
		t.Fatalf("off sent requests: %d %d %d %d %d", verify, page, claim, imports, app.other)
	}
}

// authed adds the control token "ctl" to r.
func authed(r *http.Request) *http.Request {
	r.Header.Set("Authorization", "Bearer ctl")
	return r
}

// A student shell shares the twin's network namespace, so the control
// port must refuse callers without the token.
func TestControlRequiresToken(t *testing.T) {
	g := NewGenerator("http://127.0.0.1:1", nil, "", "prog01", "c001")
	for _, auth := range []string{"", "Bearer wrong", "ctl"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/profile", strings.NewReader(`{"name":"baseline"}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		g.ControlHandler("ctl").ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || g.Profile() != "off" {
			t.Fatalf("auth %q: status %d, profile %q; want 401 and off", auth, rec.Code, g.Profile())
		}
	}
}

func TestControlWithEmptyTokenRefusesAll(t *testing.T) {
	g := NewGenerator("http://127.0.0.1:1", nil, "", "prog01", "c001")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/profile", nil)
	req.Header.Set("Authorization", "Bearer ")
	g.ControlHandler("").ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("empty token: status %d, want 401", rec.Code)
	}
}

// TestLightProfile checks the staging profile: a trickle of reads, no
// imports or clicks.
func TestLightProfile(t *testing.T) {
	p, ok := Profiles["light"]
	if !ok {
		t.Fatal("no light profile")
	}
	if p.VerifyRPS != 0.5 || p.PageRPS != 1 || p.ImportRows != 0 || p.ClickRPS != 0 {
		t.Fatalf("light = %+v; want VerifyRPS 0.5, PageRPS 1, no imports or clicks", p)
	}
	g := NewGenerator("http://127.0.0.1:1", nil, "", "prog01", "c001")
	if err := g.SetProfile("light"); err != nil {
		t.Fatalf("SetProfile(light) = %v", err)
	}
}

func TestGraduationImportRetries(t *testing.T) {
	old := importRetry
	importRetry = 50 * time.Millisecond
	defer func() { importRetry = old }()
	app := &fakeApp{failImports: 2}
	srv := httptest.NewServer(app)
	defer srv.Close()
	g := NewGenerator(srv.URL, []string{"PAA-AAAAAAAAAA"}, "tok123", "prog01", "c001")
	p := g.Profiles["graduation"]
	p.ImportRows = 5
	g.Profiles["graduation"] = p
	g.SetProfile("graduation")
	ctx, cancel := context.WithTimeout(context.Background(), 1300*time.Millisecond)
	defer cancel()
	go g.Run(ctx)
	time.Sleep(time.Second)
	if _, _, _, n := app.counts(); n != 3 {
		t.Fatalf("imports after 1 s = %d, want 3 (two failures, then success)", n)
	}
	time.Sleep(300 * time.Millisecond)
	if _, _, _, n := app.counts(); n != 3 {
		t.Fatalf("imports kept going after success: %d", n)
	}
}

func TestImportRetryStopsOnProfileChange(t *testing.T) {
	old := importRetry
	importRetry = 50 * time.Millisecond
	defer func() { importRetry = old }()
	app := &fakeApp{failImports: -1}
	srv := httptest.NewServer(app)
	defer srv.Close()
	g := NewGenerator(srv.URL, []string{"PAA-AAAAAAAAAA"}, "tok123", "prog01", "c001")
	g.SetProfile("graduation")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go g.Run(ctx)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, _, _, n := app.counts(); n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.SetProfile("light")
	time.Sleep(50 * time.Millisecond)
	_, _, _, before := app.counts()
	time.Sleep(300 * time.Millisecond)
	if _, _, _, after := app.counts(); after != before || before < 2 {
		t.Fatalf("imports before=%d after=%d; want ≥2 then no more", before, after)
	}
}
