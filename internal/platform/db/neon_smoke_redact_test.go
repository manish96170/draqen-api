package db

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	fakePass = "FAKEPASSWORD-9f8e7d"
	fakeHost = "ep-fake-host-123.region.aws.neon.tech"
	fakeURL  = "postgres://fakeuser:" + fakePass + "@" + fakeHost + "/fakedb?sslmode=require"
)

// failer fails the Nth operation (counting dial, Exec, TenantCount, NoBypass) with errors that carry the fake URL in every place an
// error can carry text: message, wrapped cause, and the server-controlled SQLSTATE and message fields.
type failer struct{ n, at int }

func (f *failer) hit() error {
	f.n++
	if f.n-1 != f.at {
		return nil
	}
	cause := fmt.Errorf("dial %s: password %s host %s", fakeURL, fakePass, fakeHost)
	return fmt.Errorf("wrapped: %w", fmt.Errorf("%w", &pgconn.PgError{Code: fakeURL, Message: fakeURL, Detail: fakePass, Hint: fakeHost, Severity: fmt.Sprint(cause)}))
}

type fakeSession struct{ f *failer }

func (s fakeSession) Exec(context.Context, string) error { return s.f.hit() }
func (s fakeSession) TenantCount(_ context.Context, _, ws string) (int, error) {
	if ws == "" {
		return 0, s.f.hit()
	}
	return 1, s.f.hit()
}
func (s fakeSession) NoBypass(context.Context) (bool, error) { return true, s.f.hit() }
func (s fakeSession) Close()                                 {}

// Every failure path of the smoke, with the fake URL and password injected into the error, must keep both out of the returned error,
// the reporter output, t.Log and the process stdout and stderr.
func TestSmokeFailurePathsNeverPrintConnectionData(t *testing.T) {
	steps := 0
	for at := 0; at < 40; at++ {
		f := &failer{at: at}
		dial := func(context.Context, string) (smokeSession, int, error) { return fakeSession{f}, 1, f.hit() }
		var out bytes.Buffer
		rep := newReporter(func(s string) { out.WriteString(s + "\n"); t.Log(s) }, fakeURL)
		oldO, oldE := os.Stdout, os.Stderr
		r, w, _ := os.Pipe()
		os.Stdout, os.Stderr = w, w
		cfg := smokeCfg{Pooled: fakeURL, Direct: fakeURL, Suffix: "abc123", Pass: "gen-pass-0123456789", AsRole: func(raw, _, _ string) string { return raw }}
		err := runSmoke(context.Background(), rep, dial, cfg)
		os.Stdout, os.Stderr = oldO, oldE
		_ = w.Close()
		piped, _ := io.ReadAll(r)
		text := out.String() + string(piped)
		if err != nil {
			text += err.Error()
			steps++
		}
		for _, bad := range []string{fakePass, fakeHost, "fakeuser", "postgres://", "gen-pass-0123456789"} {
			if strings.Contains(text, bad) {
				t.Errorf("failure at op %d leaked %q: %q", at, bad, text)
			}
		}
		if err == nil && at < 3 {
			t.Errorf("failure at op %d was swallowed", at)
		}
	}
	if steps < 10 {
		t.Fatalf("only %d failure paths exercised", steps)
	}
}

func TestSafeStateValidatesServerCode(t *testing.T) {
	for code, want := range map[string]string{"28P01": "28P01", fakeURL: "invalid", "ab123": "invalid", "": "none", "TOOLONG1": "invalid", "MARKER_CONNECTION_DATA": "invalid"} {
		var err error = &pgconn.PgError{Code: code}
		if code == "" {
			err = fmt.Errorf("plain %s", fakeURL)
		}
		if got := safeState(err); got != want {
			t.Errorf("code %q: got %q want %q", code, got, want)
		}
	}
}

func TestScrubberRemovesSecretsAndURLs(t *testing.T) {
	rep := newReporter(func(string) {}, fakeURL)
	got := rep.scrub("a " + fakePass + " b " + fakeHost + " c postgres://x:y@z/db d fakeuser")
	for _, bad := range []string{fakePass, fakeHost, "postgres://", "fakeuser"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q survived: %q", bad, got)
		}
	}
}

func TestSmokeGuardRefusesEverythingButTheReviewedSpikesTarget(t *testing.T) {
	good := smokeEnv{Enabled: "1", SpikesOK: "1", Branch: "spikes", Endpoint: "ep-spike-123", Allow: []string{"ep-spike-123"},
		Pooled: "postgres://u:" + fakePass + "@ep-spike-123-pooler.eu-central-1.aws.neon.tech/neondb?sslmode=require",
		Direct: "postgres://u:" + fakePass + "@ep-spike-123.eu-central-1.aws.neon.tech/neondb?sslmode=require"}
	if err := good.check(); err != nil {
		t.Fatalf("reviewed target refused: %v", err)
	}
	mut := map[string]func(*smokeEnv){
		"not enabled": func(e *smokeEnv) { e.Enabled = "" }, "no spikes ok": func(e *smokeEnv) { e.SpikesOK = "" },
		"branch main": func(e *smokeEnv) { e.Branch = "main" }, "not allow-listed": func(e *smokeEnv) { e.Allow = nil },
		"prod endpoint": func(e *smokeEnv) { e.Endpoint = "ep-prod-1"; e.Allow = []string{"ep-prod-1"} },
		"evil domain":   func(e *smokeEnv) { e.Pooled = strings.Replace(e.Pooled, "aws.neon.tech", "evil.invalid", 1) },
		"other host":    func(e *smokeEnv) { e.Direct = strings.Replace(e.Direct, "ep-spike-123", "ep-other-9", 1) },
		"other domain":  func(e *smokeEnv) { e.Direct = strings.Replace(e.Direct, "eu-central-1", "us-east-2", 1) },
		"prod database": func(e *smokeEnv) {
			e.Pooled = strings.Replace(e.Pooled, "neondb", "production", 1)
			e.Direct = strings.Replace(e.Direct, "neondb", "production", 1)
		},
		"different db": func(e *smokeEnv) { e.Direct = strings.Replace(e.Direct, "neondb", "other", 1) },
		"no tls":       func(e *smokeEnv) { e.Pooled = strings.Replace(e.Pooled, "sslmode=require", "sslmode=disable", 1) },
		"garbage url":  func(e *smokeEnv) { e.Pooled = "::not a url" },
	}
	for name, m := range mut {
		e := good
		m(&e)
		err := e.check()
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.ContainsAny(err.Error(), "@/:") && strings.Contains(err.Error(), "postgres") || strings.Contains(err.Error(), fakePass) ||
			strings.Contains(err.Error(), "eu-central-1") || strings.Contains(err.Error(), "ep-spike-123") || strings.Contains(err.Error(), "evil.invalid") {
			t.Errorf("%s: refusal text carries connection data: %v", name, err)
		}
	}
}
