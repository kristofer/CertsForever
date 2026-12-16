//go:build docker

package twin

import (
	"archive/tar"
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// docker runs one docker command with stdin as its input (nil for none).
//
// Parameters: t fails on an error; args are docker's arguments. Returns the
// trimmed output.
func docker(t *testing.T, stdin []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command("docker", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

// asAppFile packs the file at path as a tar archive holding certs.db, owned
// by the image's app user, for docker cp.
//
// Parameters: t fails on an error; path is the file. Returns the archive.
func asAppFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	if err := w.WriteHeader(&tar.Header{Name: "certs.db", Mode: 0o644, Size: int64(len(b)), Uid: 1000, Gid: 1000}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestTrafficAsksForTheTwinsOwnCertificates starts the image on data it
// wasn't built with, as a twin kept through an image rebuild does, and
// checks that the traffic's certificate pages are found. It needs the
// laurelposts-twin:dev image (see twin/README.md).
func TestTrafficAsksForTheTwinsOwnCertificates(t *testing.T) {
	path, _ := seedInto(t, SeedSpec{Programs: 2, Courses: 3, Certificates: 50, RandSeed: 1})
	id := docker(t, nil, "create", "-e", "SCAENA_TEAM=test", "-e", "SCAENA_OTLP_ENDPOINT=http://127.0.0.1:1", "laurelposts-twin:dev")
	t.Cleanup(func() { docker(t, nil, "rm", "-f", "-v", id) })
	docker(t, asAppFile(t, path), "cp", "-", id+":/data")
	docker(t, nil, "start", id)

	// count returns how many certificate pages were answered with status.
	count := func(status int) int {
		out := docker(t, nil, "exec", id, "sh", "-c",
			`grep '"route":"/c/{id}"' /var/log/laurelposts/app.log | grep -c '"status":`+strconv.Itoa(status)+`' || true`)
		n, err := strconv.Atoi(out)
		if err != nil {
			t.Fatalf("count of %d: %q", status, out)
		}
		return n
	}
	for range 60 {
		if count(200)+count(404) >= 20 {
			break
		}
		time.Sleep(time.Second)
	}
	if ok, missing := count(200), count(404); ok < 20 || missing > 0 {
		t.Fatalf("certificate pages: %d found, %d not found; want at least 20 found and none missing", ok, missing)
	}
}
