package obs

import (
	"net/http"

	"github.com/oklog/ulid/v2"
)

// RequestIDHeader is the header that carries a request's ID in and out.
const RequestIDHeader = "X-Request-ID"

// ValidRequestID reports whether s is safe to reuse as a request ID: 1 to
// 64 characters from A–Z, a–z, 0–9, '.', '_' and '-'. Anything else could
// forge or bloat log lines, so callers replace it with a fresh ID.
//
// Parameters: s is the candidate ID. Returns true when it is acceptable.
func ValidRequestID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// RequestIDMiddleware gives every request an ID: the incoming X-Request-ID
// when valid, otherwise a new ULID. It returns the ID in the X-Request-ID
// response header and stores it in the request context (see RequestID).
//
// Parameters: next is the handler to wrap. Returns the wrapping handler.
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !ValidRequestID(id) {
			id = ulid.Make().String()
		}
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}
