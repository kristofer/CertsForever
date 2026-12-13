// Command twintraffic sends synthetic traffic to a Scaena twin of the app
// and listens on a local control port for profile changes:
//
//	twintraffic -base http://localhost:8080 -ids /seed/ids.txt \
//	  -admin-token-file /run/twin/admin-token -control-token-file /run/twin/control-token
//	curl -X PUT -H "Authorization: Bearer $(cat /run/twin/control-token)" \
//	  -d '{"name":"graduation"}' http://127.0.0.1:9091/profile
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"certsforever/internal/twin"
)

// main parses flags and runs until SIGINT or SIGTERM; it exits 1 on error.
func main() {
	base := flag.String("base", "http://127.0.0.1:8080", "app origin")
	idsPath := flag.String("ids", "ids.txt", "file of certificate IDs, one per line")
	tokenFile := flag.String("admin-token-file", "", "file holding CERTS_ADMIN_TOKEN (for graduation imports)")
	controlTokenFile := flag.String("control-token-file", "", "file holding the bearer token the control port requires")
	program := flag.String("program", "prog01", "program (client slug) that graduation imports go to")
	course := flag.String("course", "c001", "course slug for graduation imports")
	control := flag.String("control", "127.0.0.1:9091", "control listen address")
	profile := flag.String("profile", "baseline", "starting profile: off, light, baseline or graduation")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *base, *idsPath, *tokenFile, *controlTokenFile, *program, *course, *control, *profile); err != nil {
		fmt.Fprintln(os.Stderr, "twintraffic:", err)
		os.Exit(1)
	}
}

// run loads the IDs and token, starts the control server and sends
// traffic until ctx ends.
//
// Parameters: ctx ends the run; the rest mirror the flags. Returns an
// error if a file can't be read, the profile is unknown or the control
// port can't be opened.
func run(ctx context.Context, base, idsPath, tokenFile, controlTokenFile, program, course, control, profile string) error {
	ids, err := readLines(idsPath)
	if err != nil {
		return err
	}
	token, err := readToken(tokenFile)
	if err != nil {
		return err
	}
	controlToken, err := readToken(controlTokenFile)
	if err != nil {
		return err
	}
	if controlToken == "" {
		return errors.New("-control-token-file is required: the control port refuses callers without a token")
	}
	g := twin.NewGenerator(base, ids, token, program, course)
	if err := g.SetProfile(profile); err != nil {
		return err
	}
	srv := &http.Server{Addr: control, Handler: g.ControlHandler(controlToken), ReadHeaderTimeout: 5 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	go g.Run(ctx)
	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// readToken returns the trimmed contents of the file at path.
//
// Parameters: path is the file, or "" for none. Returns the token ("" when
// path is ""), or a read error.
func readToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// readLines returns the non-empty lines of the file at path.
//
// Parameters: path is the file. Returns its lines, or a read error.
func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}
