//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var seatFns = []string{
	"billing.seat_ledger_begin(uuid,text)",
	"billing.seat_ledger_append(uuid,uuid,uuid,text,text,timestamp with time zone,uuid,text,bigint,bigint,text,bigint,text,bigint,date,date,text,uuid)",
	"billing.seat_ledger_by_key(uuid,text)", "billing.seat_ledger_head(uuid)", "billing.seat_peak_between(uuid,timestamp with time zone,timestamp with time zone)",
	"billing.seat_snapshot_put(uuid,date,integer,integer,integer,integer,integer,bigint,bigint,text,jsonb,boolean)", "billing.seat_snapshots_between(uuid,date,date)",
	"billing.seat_trueup_settle(uuid,text,text,text)",
}

// seatTx runs fn as draqen_worker in one transaction whose context workspace is ws, with the transaction in the ctx as the adapter expects.
func seatTx(e *env, t testing.TB, ws uuid.UUID, fn func(ctx context.Context) error) error {
	t.Helper()
	c, err := pgx.Connect(context.Background(), e.dsn("draqen_worker", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(context.Background()) }()
	tx, err := c.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `SELECT set_config('app.workspace_id', $1, true)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: db.QuerierOfTx(tx), Writes: true})
	if err := fn(ctx); err != nil {
		_ = tx.Rollback(context.Background())
		return err
	}
	return tx.Commit(context.Background())
}

func seatRow(ws uuid.UUID, key string, head billing.LedgerHead, delta billing.Seats) billing.LedgerRow {
	return billing.LedgerRow{ID: uuid.New(), Workspace: ws, UserID: uuid.New(), SourceEventID: uuid.New(), Kind: billing.KindSeatAdded, MemberType: "internal", PlanKey: "team",
		Status: billing.StatusApplied, Key: key, OccurredAt: time.Now().UTC().Truncate(time.Microsecond), Delta: delta, After: head.After + delta}
}

func appendSeat(e *env, t testing.TB, ws uuid.UUID, key string) (billing.AppendResult, error) {
	var res billing.AppendResult
	err := seatTx(e, t, ws, func(ctx context.Context) (err error) {
		res, err = billing.PgSeatStore{}.AppendAtHead(ctx, ws, key, func(h billing.LedgerHead) (billing.LedgerRow, error) {
			return seatRow(ws, key, h, billing.SeatUnit), nil
		})
		return
	})
	return res, err
}

func TestSeatLedgerGrantsAndShape(t *testing.T) {
	e := setup(t)
	for _, f := range seatFns {
		for role, want := range map[string]bool{"draqen_worker": true, "draqen_app": false, "draqen_system": false, "draqen_authn": false, "draqen_public": false, "draqen_reporting": false,
			"draqen_rollup": false, "draqen_instance": false} {
			got := column(t, e, `SELECT has_function_privilege($1, $2::regprocedure, 'EXECUTE')::text`, role, f)
			if got[0] != fmt.Sprint(want) {
				t.Errorf("%s EXECUTE on %s: %v, want %v", role, f, got, want)
			}
		}
		if got := column(t, e, `SELECT (p.prosecdef AND p.proowner = 'draqen_definer'::regrole AND NOT r.rolcanlogin AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp'] AND NOT EXISTS
		  (SELECT 1 FROM aclexplode(p.proacl) x WHERE x.grantee = 0))::text FROM pg_proc p, pg_roles r WHERE p.oid = $1::regprocedure AND r.oid = p.proowner`, f); got[0] != "true" {
			t.Errorf("%s: owner, definer, search_path or PUBLIC grant wrong", f)
		}
	}
}

func TestSeatLedgerAppendReplayAndRefusals(t *testing.T) {
	e := setup(t)
	r1, err := appendSeat(e, t, wsA, "seat:a:1")
	if err != nil || r1.Existing || r1.Row.After != billing.SeatUnit {
		t.Fatalf("first append: %+v %v", r1, err)
	}
	r2, err := appendSeat(e, t, wsA, "seat:a:1")
	if err != nil || !r2.Existing || r2.Row.ID != r1.Row.ID || r2.Row.After != r1.Row.After {
		t.Fatalf("replay: %+v %v", r2, err)
	}
	if n := column(t, e, `SELECT count(*)::text FROM billing_events WHERE workspace_id = $1`, wsA); n[0] != "1" {
		t.Errorf("rows after replay: %v", n)
	}
	// wrong workspace: the argument is wB, the context is wA
	err = seatTx(e, t, wsA, func(ctx context.Context) error {
		_, err := billing.PgSeatStore{}.Head(ctx, wsB)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("head of another workspace: %v, want 42501", err)
	}
	err = seatTx(e, t, wsA, func(ctx context.Context) error {
		_, err := billing.PgSeatStore{}.AppendAtHead(ctx, wsB, "k", func(h billing.LedgerHead) (billing.LedgerRow, error) { return seatRow(wsB, "k", h, 100), nil })
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("append for another workspace: %v, want 42501", err)
	}
	// no context at all
	c := e.conn(t, "draqen_worker", "draqen")
	if _, err := c.Exec(context.Background(), `SELECT * FROM billing.seat_ledger_head($1)`, wsA); sqlState(err) != "42501" {
		t.Errorf("no context: %v, want 42501", err)
	}
	// build error writes nothing
	boom := fmt.Errorf("boom")
	err = seatTx(e, t, wsA, func(ctx context.Context) error {
		_, err := billing.PgSeatStore{}.AppendAtHead(ctx, wsA, "seat:a:err", func(billing.LedgerHead) (billing.LedgerRow, error) { return billing.LedgerRow{}, boom })
		return err
	})
	if err != boom {
		t.Errorf("build error: %v", err)
	}
	if n := column(t, e, `SELECT count(*)::text FROM billing_events WHERE idempotency_key = 'seat:a:err'`); n[0] != "0" {
		t.Errorf("row written on a build error")
	}
}

func TestSeatLedgerDirectAccessRefused(t *testing.T) {
	e := setup(t)
	if _, err := appendSeat(e, t, wsA, "seat:a:d1"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ins := `INSERT INTO billing_events (id, workspace_id, kind, occurred_at, delta_seats, seats_after, plan_key, status, idempotency_key) VALUES (gen_random_uuid(), $1, 'seat_added', now(), 1, 1, 'x', 'applied', 'direct')`
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system"} {
		tx, done := inRole(e, t, role, wsA.String())
		for name, q := range map[string]string{"insert": ins, "update": `UPDATE billing_events SET status = 'skipped'`, "delete": `DELETE FROM billing_events`, "select": `SELECT count(*) FROM billing_events`,
			"snap insert": `INSERT INTO seat_snapshots (workspace_id, day, internal_count, customer_count, guest_count, suspended_count, excluded_count, billable_seats, seat_policy, peak_billable_seats) VALUES ($1, '2026-01-01', 0,0,0,0,0,0,'weighted',0)`} {
			if role == "draqen_app" && name == "select" {
				continue
			}
			var args []any
			if name == "insert" || name == "snap insert" {
				args = []any{wsA}
			}
			if _, st := try(tx, q, args...); st != "42501" {
				t.Errorf("%s %s: state %q, want 42501", role, name, st)
			}
		}
		done()
	}
	_ = ctx
}
