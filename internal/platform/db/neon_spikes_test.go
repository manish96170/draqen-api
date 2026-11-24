//go:build spikes

package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Opt-in Neon smoke (F00 U55): `DRAQEN_NEON_SMOKE=1 DRAQEN_SPIKES_OK=1 NEON_BRANCH=spikes DRAQEN_NEON_SMOKE_ENDPOINT=ep-... go test -tags
// spikes -run TestNeonSmoke ./internal/platform/db`, with DATABASE_URL (pooled) and DATABASE_URL_UNPOOLED of the spikes branch in the
// PROCESS ENVIRONMENT. It reads no file but deploy/neon/spikes_endpoints.txt (endpoint ids only), writes none, and prints no URL, host,
// user or password: all output passes the reporter's scrubber and errors carry the step name and a validated SQLSTATE only. It
// skips (not passes) unless opted in, and refuses unless the target is on the reviewed allow-list (see smokeEnv.check).
// Recovery after an interrupted run: drop the schema and role named draqen_smoke_<hex> on the spikes branch.
type pgxSession struct{ c *pgx.Conn }

func (s pgxSession) Exec(ctx context.Context, sql string) error {
	_, err := s.c.Exec(ctx, sql)
	return err
}
func (s pgxSession) Close() { _ = s.c.Close(context.Background()) }

func (s pgxSession) TenantCount(ctx context.Context, schema, ws string) (int, error) {
	tx, err := s.c.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws); err != nil {
		return 0, err
	}
	var n int
	return n, tx.QueryRow(ctx, "SELECT count(*) FROM "+schema+".items").Scan(&n)
}

func (s pgxSession) NoBypass(ctx context.Context) (bool, error) {
	var bypass bool
	err := s.c.QueryRow(ctx, "SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&bypass)
	return !bypass, err
}

// pgxDial retries only connect-class failures (nothing ran yet), counted, as the product wake retry does.
func pgxDial(ctx context.Context, dsn string) (smokeSession, int, error) {
	var err error
	for attempt := 1; attempt <= 4; attempt++ {
		var c *pgx.Conn
		if c, err = pgx.Connect(ctx, dsn); err == nil {
			return pgxSession{c}, attempt, nil
		}
		var pce *pgconn.ConnectError
		if !isWake(err) && !errors.As(err, &pce) {
			return nil, attempt, err
		}
		time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
	}
	return nil, 4, err
}

func asRole(raw, role, pw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = url.UserPassword(role, pw)
	return u.String()
}

func TestNeonSmoke(t *testing.T) {
	env := smokeEnv{Enabled: os.Getenv("DRAQEN_NEON_SMOKE"), SpikesOK: os.Getenv("DRAQEN_SPIKES_OK"), Branch: os.Getenv("NEON_BRANCH"),
		Endpoint: os.Getenv("DRAQEN_NEON_SMOKE_ENDPOINT"), Pooled: os.Getenv("DATABASE_URL"), Direct: os.Getenv("DATABASE_URL_UNPOOLED"),
		Allow: loadAllow("../../../deploy/neon/spikes_endpoints.txt")}
	rep := newReporter(func(s string) { t.Log(s) }, env.Pooled, env.Direct)
	switch err := env.check(); {
	case errors.Is(err, errSkip):
		t.Skip("DRAQEN_NEON_SMOKE is not 1: skipped, not passed")
	case err != nil:
		t.Fatal(rep.scrub(err.Error()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b := make([]byte, 30)
	_, _ = rand.Read(b)
	cfg := smokeCfg{Pooled: env.Pooled, Direct: env.Direct, Suffix: hex.EncodeToString(b[:6]), Pass: hex.EncodeToString(b[6:]) + "Aa1", AsRole: asRole}
	if err := runSmoke(ctx, rep, pgxDial, cfg); err != nil {
		t.Fatal(rep.scrub(err.Error()))
	}
}
