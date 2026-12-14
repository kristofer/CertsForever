package web

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// readWait is how long a public page waits on the database (most often
// for a free reader connection) before answering 503.
var readWait = 15 * time.Second

// readerTimeout answers 503 when err says a public page's database call
// ran out of time, and logs why: "timeout acquiring connection" when the
// reader pool was full, otherwise "database query timed out".
//
// Parameters: w and r are the request; err is the store call's error.
// Returns true when it has answered the request.
func (s *Server) readerTimeout(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	st := s.store.ReaderStats()
	msg := "database query timed out"
	if st.InUse >= st.MaxOpenConnections {
		msg = "timeout acquiring connection"
	}
	s.log.ErrorContext(r.Context(), msg, "in_use", st.InUse, "max_open", st.MaxOpenConnections, "wait_count", st.WaitCount)
	s.message(w, r, http.StatusServiceUnavailable, "Busy", "Laurelposts is busy. Try again in a minute.")
	return true
}
