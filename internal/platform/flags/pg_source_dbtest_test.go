//go:build dbtest

package flags_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	bg  = context.Background()
)

type faultDB struct {
	db.DB
	beginErr, queryErr error
}

type faultTx struct {
	db.Tx
	err error
}

func (f faultDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if f.beginErr != nil {
		return f.beginErr
	}
	return f.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, faultTx{tx, f.queryErr}) })
}

func (t faultTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	if t.err != nil {
		return failedBatch{err: t.err}
	}
	return t.Tx.SendBatch(ctx, b)
}

type failedBatch struct {
	pgx.BatchResults
	err error
}

func (f failedBatch) Query() (pgx.Rows, error) { return nil, f.err }
func (f failedBatch) Close() error             { return nil }

// seed writes feature_flags rows as the schema owner; the NULL-workspace rows need FORCE RLS lifted for the statement block.
func seed(t *testing.T, d *testkit.TestDB, sql string) {
	t.Helper()
	d.OwnerExec(t, "ALTER TABLE feature_flags NO FORCE ROW LEVEL SECURITY;"+sql+";ALTER TABLE feature_flags FORCE ROW LEVEL SECURITY")
}

func row(key string, ws any, on bool, pct int, payload, exp string) string {
	return fmt.Sprintf(`INSERT INTO feature_flags (id, key, workspace_id, is_enabled, rollout_percent, payload, expires_at) VALUES (gen_random_uuid(), '%s', %s, %v, %d, '%s', %s)`,
		key, ws, on, pct, payload, exp)
}

func newSource(t *testing.T) (*flags.PgSource, *testkit.TestDB, db.DB) {
	t.Helper()
	d := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	s, err := flags.NewPgSource(h)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, h
}

func byKey(rows []flags.Flag) map[string]flags.Flag {
	m := map[string]flags.Flag{}
	for _, f := range rows {
		m[f.Key] = f
	}
	return m
}

func TestLoadReadsInstanceAndWorkspaceRowsUnderTenantContext(t *testing.T) {
	s, d, _ := newSource(t)
	seed(t, d, row("a.inst", "NULL", true, 40, `{"v":1}`, "'2027-01-01 00:00:00+00'")+";"+
		row("a.both", "NULL", true, 100, "{}", "NULL")+";"+row("a.both", "'"+wsA.String()+"'", false, 0, `{"w":"A"}`, "NULL")+";"+
		row("a.onlyb", "'"+wsB.String()+"'", true, 100, "{}", "NULL"))
	rows, err := s.Load(bg, wsA)
	if err != nil {
		t.Fatal(err)
	}
	got := byKey(rows)
	if len(rows) != 2 || got["a.onlyb"].Key != "" {
		t.Fatalf("workspace A sees its rows and the defaults only: %+v", rows)
	}
	in := got["a.inst"]
	if in.Workspace != uuid.Nil || !in.Enabled || in.Rollout != 40 || string(in.Payload) != `{"v": 1}` || in.ExpiresAt == nil || in.ExpiresAt.Year() != 2027 {
		t.Fatalf("instance row: %+v", in)
	}
	if b := got["a.both"]; b.Workspace != wsA || b.Enabled || b.Rollout != 0 || string(b.Payload) != `{"w": "A"}` {
		t.Fatalf("a workspace row replaces the default: %+v", b)
	}
	rows, err = s.Load(bg, wsB)
	if err != nil || len(rows) != 3 || byKey(rows)["a.both"].Workspace != uuid.Nil || byKey(rows)["a.onlyb"].Workspace != wsB {
		t.Fatalf("workspace B: %v %+v", err, rows)
	}
}

func TestLoadNilWorkspaceNeedsAnActorAndReturnsDefaultsOnly(t *testing.T) {
	s, d, _ := newSource(t)
	seed(t, d, row("a.inst", "NULL", true, 100, "{}", "NULL")+";"+row("a.ws", "'"+wsA.String()+"'", true, 100, "{}", "NULL"))
	if _, err := s.Load(bg, uuid.Nil); !errors.Is(err, db.ErrNoActor) {
		t.Fatalf("no tenant named and no actor: %v", err)
	}
	ctx := reqctx.WithActor(bg, reqctx.Actor{UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	rows, err := s.Load(ctx, uuid.Nil)
	if err != nil || len(rows) != 1 || rows[0].Key != "a.inst" || rows[0].Workspace != uuid.Nil {
		t.Fatalf("defaults only: %v %+v", err, rows)
	}
}

func TestMissingKeysAndEmptyTable(t *testing.T) {
	s, _, _ := newSource(t)
	rows, err := s.Load(bg, wsA)
	if err != nil || len(rows) != 0 {
		t.Fatalf("empty table: %v %+v", err, rows)
	}
	e, err := flags.New(flags.Deps{Source: s, Clock: clock.System()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: wsA, UserID: uuid.New()})
	if e.Enabled(ctx, "no.such.flag") {
		t.Fatal("an absent flag is off")
	}
	if found, err := e.Variant(ctx, "no.such.flag", &struct{}{}); found || err != nil {
		t.Fatalf("absent variant: %v %v", found, err)
	}
}

func TestErrorPathsAndCancel(t *testing.T) {
	s, _, h := newSource(t)
	boom := errors.New("boom")
	for name, f := range map[string]faultDB{"begin": {DB: h, beginErr: boom}, "query": {DB: h, queryErr: boom}} {
		fs, _ := flags.NewPgSource(f)
		if rows, err := fs.Load(bg, wsA); !errors.Is(err, boom) || rows != nil {
			t.Errorf("%s: %v %v", name, rows, err)
		}
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if rows, err := s.Load(ctx, wsA); err == nil || rows != nil {
		t.Fatalf("a cancelled context must fail: %v %v", rows, err)
	}
	if _, err := flags.NewPgSource(nil); err == nil {
		t.Fatal("a nil db handle is refused")
	}
}
