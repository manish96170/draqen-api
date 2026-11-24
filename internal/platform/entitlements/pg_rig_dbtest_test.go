//go:build dbtest

package entitlements_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA  = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB  = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	now0 = time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	bg   = context.Background()
)

type fixedEpoch struct{}

func (fixedEpoch) Epoch(context.Context, uuid.UUID) (int64, error) { return 1, nil }

// standIn: app.set_context is the only thing no merged migration provides (U58 owns it); every table comes from the migrations.
const standIn = `CREATE SCHEMA IF NOT EXISTS app;
CREATE OR REPLACE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false)
RETURNS TABLE (roles_epoch bigint, authz_epoch bigint) LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;
GRANT USAGE ON SCHEMA app TO draqen_app;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app;`

// faultPool fails WithTx, or any statement whose text contains failOn.
type faultPool struct {
	db.DB
	failBegin bool
	failOn    string
}

type faultTx struct {
	db.Tx
	p *faultPool
}

func (p *faultPool) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if p.failBegin {
		return errors.New("boom")
	}
	return p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, &faultTx{tx, p}) })
}

func (t *faultTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	if t.p.failOn != "" && strings.Contains(b.QueuedQueries[0].SQL, t.p.failOn) {
		return failedBatch{}
	}
	return t.Tx.SendBatch(ctx, b)
}

type failedBatch struct{}

var errBoom = errors.New("boom")

func (failedBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errBoom }
func (failedBatch) Query() (pgx.Rows, error)         { return nil, errBoom }
func (failedBatch) QueryRow() pgx.Row                { return errRow{} }
func (failedBatch) Close() error                     { return nil }

type errRow struct{}

func (errRow) Scan(...any) error { return errBoom }

type rig struct {
	d   *testkit.TestDB
	fp  *faultPool
	clk *clock.FakeClock
	eng *entitlements.Engine
	ld  *entitlements.PgLoader
}

func newRig(t *testing.T) *rig { return newRigTTL(t, time.Millisecond) }

func newRigTTL(t *testing.T, ttl time.Duration, opts ...entitlements.PgOption) *rig {
	t.Helper()
	return newRigM(t, ttl, nil, opts...)
}

func newRigM(t *testing.T, ttl time.Duration, m obs.Metrics, opts ...entitlements.PgOption) *rig {
	t.Helper()
	d := testkit.NewDB(t)
	d.OwnerExec(t, standIn)
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	r := &rig{d: d, fp: &faultPool{DB: dbh}, clk: clock.Fake(now0)}
	if r.ld, err = entitlements.NewPgLoader(r.fp, r.clk, opts...); err != nil {
		t.Fatal(err)
	}
	if r.eng, err = entitlements.New(entitlements.Deps{Source: r.ld, Epochs: fixedEpoch{}, Clock: r.clk, TTL: ttl, Metrics: m}); err != nil {
		t.Fatal(err)
	}
	return r
}

// owner runs fixture SQL scoped to one workspace (FORCE RLS applies to the owner too).
func (r *rig) owner(t *testing.T, ws uuid.UUID, sql string) {
	t.Helper()
	r.d.OwnerExec(t, fmt.Sprintf("SELECT set_config('app.workspace_id', '%s', false); %s", ws, sql))
}

func (r *rig) plan(t *testing.T, ws uuid.UUID, plan, status, col, val string) {
	t.Helper()
	if col != "" {
		col, val = ", "+col, ", '"+val+"'"
	}
	r.owner(t, ws, fmt.Sprintf(`INSERT INTO workspace_plans (workspace_id, plan_key, status%s) VALUES ('%s', '%s', '%s'%s)`, col, ws, plan, status, val))
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func limit(t *testing.T, e *entitlements.Engine, ws uuid.UUID, key string) (int64, bool) {
	t.Helper()
	return e.Limit(bg, ws, key)
}
func (failedBatch) Tx() pgx.Tx { return nil }
