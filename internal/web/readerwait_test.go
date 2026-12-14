package web

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"certsforever/internal/stagehooks"
)

// holdReaders captures the reader pool through the stage hook and holds
// every connection in it until the returned release is called.
func holdReaders(t *testing.T, pool **sql.DB) (release func()) {
	t.Helper()
	db := *pool
	n := db.Stats().MaxOpenConnections
	conns := make([]*sql.Conn, 0, n)
	for range n {
		c, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	return func() {
		for _, c := range conns {
			c.Close()
		}
	}
}

// testReaderWait checks that path answers 503 within 2 s while every
// reader connection is held, logs "timeout acquiring connection", and
// answers 200 once the connections are back.
func testReaderWait(t *testing.T, path func(id string) string) {
	old := readWait
	readWait = 200 * time.Millisecond
	defer func() { readWait = old }()
	var pool *sql.DB
	defer stagehooks.Set(stagehooks.Hooks{ReaderPool: func(db *sql.DB) { pool = db }})()
	logs := &syncBuffer{}
	h := newHarnessWith(t, &harnessOpts{logOut: logs})
	id, _ := h.issueOne("zcw", "ZCW", "Zip Code Wilmington", "https://zipcode.example/apply", "java", "Ada")

	release := holdReaders(t, &pool)
	start := time.Now()
	resp, body := h.do("GET", path(id), "", "", false)
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v while the pool was full", took)
	}
	if resp.StatusCode != 503 || !strings.Contains(body, "busy") {
		t.Fatalf("pool full: %d %q", resp.StatusCode, body)
	}
	found := false
	for _, l := range logs.lines(t) {
		if l["msg"] == "timeout acquiring connection" && l["max_open"] == float64(8) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no \"timeout acquiring connection\" log with max_open=8")
	}
	release()
	if resp, _ := h.do("GET", path(id), "", "", false); resp.StatusCode != 200 {
		t.Fatalf("after release: %d", resp.StatusCode)
	}
}

func TestCertificatePageWaitsBoundedForReader(t *testing.T) {
	testReaderWait(t, func(id string) string { return "/c/" + id })
}

func TestCredentialJSONWaitsBoundedForReader(t *testing.T) {
	testReaderWait(t, func(id string) string { return "/c/" + id + "/credential.json" })
}
