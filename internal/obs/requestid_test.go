package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serveWithID runs RequestIDMiddleware for one request carrying the given
// X-Request-ID ("" sends none). It returns the response header and the ID
// the handler saw in its context.
func serveWithID(t *testing.T, incoming string) (header, seen string) {
	t.Helper()
	h := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestID(r.Context())
	}))
	req := httptest.NewRequest("GET", "/", nil)
	if incoming != "" {
		req.Header.Set("X-Request-ID", incoming)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Header().Get("X-Request-ID"), seen
}

func TestRequestIDReusedWhenValid(t *testing.T) {
	header, seen := serveWithID(t, "abc-123")
	if header != "abc-123" || seen != "abc-123" {
		t.Fatalf("header %q, seen %q; want abc-123 for both", header, seen)
	}
}

func TestRequestIDReplacedWhenInvalid(t *testing.T) {
	for _, bad := range []string{strings.Repeat("a", 2048), "a\nb", `a"b`, "a b"} {
		header, seen := serveWithID(t, bad)
		if header == bad || len(header) != 26 || seen != header {
			t.Errorf("incoming %.20q: header %q, seen %q; want a fresh 26-char ULID", bad, header, seen)
		}
	}
}

func TestRequestIDGeneratedWhenMissing(t *testing.T) {
	a, seenA := serveWithID(t, "")
	b, _ := serveWithID(t, "")
	if len(a) != 26 || a != seenA {
		t.Fatalf("header %q, seen %q; want matching 26-char ULID", a, seenA)
	}
	if a == b {
		t.Fatalf("two requests got the same ID %q", a)
	}
}

func TestValidRequestID(t *testing.T) {
	cases := map[string]bool{"": false, "a": true, "A.b_c-9": true, strings.Repeat("x", 64): true,
		strings.Repeat("x", 65): false, "a/b": false, "é": false}
	for in, want := range cases {
		if got := ValidRequestID(in); got != want {
			t.Errorf("ValidRequestID(%q) = %v, want %v", in, got, want)
		}
	}
}
