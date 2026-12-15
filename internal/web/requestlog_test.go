package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a bytes.Buffer safe for the server's concurrent writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// lines returns every JSON log line written so far.
func (b *syncBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(b.buf.Bytes()))
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("log line is not JSON: %q", sc.Text())
		}
		out = append(out, m)
	}
	return out
}

// raw returns everything logged so far.
func (b *syncBuffer) raw() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRequestLogLineHasRouteAndRequestID(t *testing.T) {
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	resp, _ := h.do("GET", "/c/ZCW-0000000000", "", "", false)
	id := resp.Header.Get("X-Request-ID")
	if id == "" {
		t.Fatal("no X-Request-ID response header")
	}
	for _, l := range logs.lines(t) {
		if l["msg"] != "http" {
			continue
		}
		if l["route"] != "/c/{id}" || l["path"] != "/c/ZCW-0000000000" || l["status"] != float64(404) ||
			l["method"] != "GET" || l["request_id"] != id {
			t.Fatalf("request line = %v; want route /c/{id}, status 404, request_id %s", l, id)
		}
		if _, ok := l["dur_ms"].(float64); !ok {
			t.Fatalf("dur_ms missing: %v", l)
		}
		return
	}
	t.Fatalf("no http line in %s", logs.raw())
}

func TestHandlerErrorLinesShareTheRequestID(t *testing.T) {
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	h.st.Close()
	resp, _ := h.do("GET", "/readyz", "", "", false)
	id := resp.Header.Get("X-Request-ID")
	var sawErr, sawHTTP bool
	for _, l := range logs.lines(t) {
		switch l["msg"] {
		case "readiness check failed":
			sawErr = l["request_id"] == id
		case "http":
			sawHTTP = l["request_id"] == id
		}
	}
	if !sawErr || !sawHTTP {
		t.Fatalf("want error and http lines with request_id %s; got %s", id, logs.raw())
	}
}

func TestClaimTokenNotInRequestLog(t *testing.T) {
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	h.do("GET", "/claim/secret-token", "", "", false)
	h.do("GET", "/login/secret-token", "", "", false)
	if strings.Contains(logs.raw(), "secret-token") {
		t.Fatalf("token leaked into logs: %s", logs.raw())
	}
	for _, l := range logs.lines(t) {
		if l["msg"] == "http" && l["path"] != "/claim/…" && l["path"] != "/login/…" {
			t.Fatalf("path = %v, want redacted claim or login path", l["path"])
		}
	}
}

func TestTokenResponseHeaders(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/claim/invalid", "/claim/invalid/linkedin/add", "/login/invalid"} {
		resp, _ := h.do("GET", path, "", "", false)
		if resp.Header.Get("Referrer-Policy") != "origin" || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s headers: %v", path, resp.Header)
		}
	}
}

func TestUnmatchedRouteIsEmpty(t *testing.T) {
	req, _ := http.NewRequest("GET", "/nothing-here", nil)
	if got := routeOf(req); got != "" {
		t.Fatalf("routeOf(unmatched) = %q, want empty", got)
	}
	req.Pattern = "GET /c/{id}"
	if got := routeOf(req); got != "/c/{id}" {
		t.Fatalf("routeOf = %q, want /c/{id}", got)
	}
	req.Pattern = "GET /{$}"
	if got := routeOf(req); got != "/" {
		t.Fatalf("routeOf root = %q, want /", got)
	}
	req.Pattern = "/mcp"
	if got := routeOf(req); got != "/mcp" {
		t.Fatalf("routeOf method-less = %q, want /mcp", got)
	}
}

// The sign-in link is looked up and queued after the response; its log
// lines must still carry the request's ID.
func TestSignInBackgroundWorkKeepsTheRequestID(t *testing.T) {
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	h.st.Close() // make the background lookup fail and log
	resp, _ := h.browser().send("POST", "/login", url.Values{"email": {"someone@zcw.example"}})
	id := resp.Header.Get("X-Request-ID")
	for i := 0; i < 200; i++ {
		for _, l := range logs.lines(t) {
			if l["msg"] != "login lookup" {
				continue
			}
			if l["request_id"] != id {
				t.Fatalf("login lookup line has request_id %v, want %s", l["request_id"], id)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no login lookup line in %s", logs.raw())
}
