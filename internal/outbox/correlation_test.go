package outbox

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"certsforever/internal/emails"
	"certsforever/internal/obs"
	"certsforever/internal/store"
)

func TestWorkerLogsCarryQueuingRequestID(t *testing.T) {
	f := setup(t)
	var buf bytes.Buffer
	f.w.Log = slog.New(obs.NewLogHandler(slog.NewJSONHandler(&buf, nil), "test"))
	m, _ := emails.SignIn(f.w.Platform, "ada@example.com", secretLink, 15)
	if _, err := f.q.Send(obs.WithRequestID(context.Background(), "r1"), store.Scope{}, "sign_in", m, "", ""); err != nil {
		t.Fatal(err)
	}
	if done, err := f.w.deliverOne(context.Background()); !done || err != nil {
		t.Fatalf("deliverOne: %v %v", done, err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("worker logged nothing")
	}
	for _, l := range lines {
		var got map[string]any
		json.Unmarshal([]byte(l), &got)
		if got["request_id"] != "r1" {
			t.Errorf("line without request_id r1: %s", l)
		}
	}
}
