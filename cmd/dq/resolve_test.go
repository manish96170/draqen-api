//go:build ops

package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
)

// hostile is a resolver that answers every name with a non-loopback address (TEST-NET-1) and a dialer that records the addresses it is asked
// to reach and never connects.
type hostile struct {
	lookups, dials atomic.Int32
	dialed, names  []string
}

func (h *hostile) apply(c *pgconn.Config) {
	c.LookupFunc = func(_ context.Context, host string) ([]string, error) {
		h.lookups.Add(1)
		if net.ParseIP(host) != nil { // a real resolver returns a literal address unchanged; only names are hostile
			return []string{host}, nil
		}
		h.names = append(h.names, host)
		return []string{"192.0.2.1"}, nil
	}
	c.DialFunc = func(_ context.Context, _, addr string) (net.Conn, error) {
		h.dials.Add(1)
		h.dialed = append(h.dialed, addr)
		return nil, errors.New("blocked by test")
	}
}

func (h *hostile) connect(t *testing.T, dsn string) {
	t.Helper()
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	h.apply(cfg)
	if _, err := pgconn.ConnectConfig(context.Background(), cfg); err == nil {
		t.Fatal("connected")
	}
}

// Control: the original DSN makes the driver resolve localhost, and the hostile resolver sends it to a non-loopback address. The DSN that
// devtool returns names 127.0.0.1, so the resolver is never asked for a name and the only address dialled is the loopback one.
func TestLocalhostNeverReachesTheResolver(t *testing.T) {
	const raw = "postgres://u:p@localhost:5432/db?sslmode=disable"
	var ctl hostile
	ctl.connect(t, raw)
	if len(ctl.names) == 0 || !strings.Contains(strings.Join(ctl.dialed, " "), "192.0.2.1") {
		t.Fatalf("control: the hostile resolver was not used (names %v dialed %v)", ctl.names, ctl.dialed)
	}
	var captured string
	env := env(t, map[string]string{"STAGE": "dev"}, &dockerLog{})
	env.Migrate = func(_ context.Context, get func(string) string, _ []string) error {
		captured = get("DB_MIGRATE_DSN")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	devtool.Main(ctx, env, []string{"dev", "--stub", "--no-seed", "--timeout", "1s", "--dsn", raw})
	if captured == "" || strings.Contains(captured, "localhost") {
		t.Fatalf("the migration got %q", captured)
	}
	var h hostile
	h.connect(t, captured)
	if len(h.names) != 0 {
		t.Fatalf("the resolver was asked to resolve names %v", h.names)
	}
	for _, a := range h.dialed {
		if !strings.HasPrefix(a, "127.0.0.1:") {
			t.Fatalf("dialled %s", a)
		}
	}
	if h.dials.Load() == 0 {
		t.Fatal("nothing was dialled, the test proves nothing")
	}
}
