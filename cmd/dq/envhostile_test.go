//go:build ops

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
)

// Hostile PG_* values must not move the connection: the DSN dq dev gives the migration is parsed by the real driver with the recording
// dialer and may only ever dial 127.0.0.1; values that cannot be kept inside their part of the URL are refused before docker.
func TestHostilePostgresEnvironmentNeverDialsOutside(t *testing.T) {
	const evil = "192.0.2.1"
	free, _ := listener(t) // any valid port number
	cases := []map[string]string{
		{"PG_PASSWORD": "pass@" + evil + ":5432/db"}, {"PG_PASSWORD": "x@" + evil + ":5432/db?host=" + evil}, {"PG_USER": "u@" + evil},
		{"PG_USER": "u:p@" + evil + "/x#"}, {"PG_DB": "db?host=" + evil}, {"PG_DB": "db?hostaddr=" + evil}, {"PG_DB": "x/../?host=" + evil},
		{"PG_PORT": "5432@" + evil + ":5432"}, {"PG_PORT": "5432/db?host=" + evil}, {"PG_PASSWORD": "a\nb@" + evil}, {"PG_PASSWORD": "%40" + evil},
	}
	connected := 0
	for _, c := range cases {
		kv := map[string]string{"STAGE": "dev", "HTTP_ADDR": "127.0.0.1:" + free}
		for k, v := range c {
			kv[k] = v
		}
		var captured string
		d := &dockerLog{}
		e := env(t, kv, d)
		e.Migrate = func(_ context.Context, get func(string) string, _ []string) error {
			captured = get("DB_MIGRATE_DSN")
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		code := devtool.Main(ctx, e, []string{"dev", "--stub", "--no-seed", "--timeout", "500ms"})
		cancel()
		if captured == "" {
			if code == 0 || d.n.Load() != 0 {
				t.Errorf("%v: refused with exit %d but docker ran %d times", c, code, d.n.Load())
			}
			continue
		}
		connected++
		var h hostile
		h.connect(t, captured)
		for _, a := range h.dialed {
			if !strings.HasPrefix(a, "127.0.0.1:") {
				t.Errorf("%v: dialled %s from %q", c, a, captured)
			}
		}
		if len(h.names) != 0 || h.dials.Load() == 0 {
			t.Errorf("%v: names %v dials %d", c, h.names, h.dials.Load())
		}
	}
	if connected < 8 {
		t.Fatalf("only %d of %d cases reached the driver; the rest were refused", connected, len(cases))
	}
}
