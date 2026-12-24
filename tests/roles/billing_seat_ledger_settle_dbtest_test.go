//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestSeatLedgerIsAppendOnlyAndSettlesOnce(t *testing.T) {
	e := setup(t)
	if _, err := appendSeat(e, t, wsA, "seat:a:s1"); err != nil {
		t.Fatal(err)
	}
	amt := int64(500)
	tk := "trueup:a:2026-11-01"
	err := seatTx(e, t, wsA, func(ctx context.Context) error {
		_, err := billing.PgSeatStore{}.AppendAtHead(ctx, wsA, tk, func(h billing.LedgerHead) (billing.LedgerRow, error) {
			return billing.LedgerRow{ID: uuid.New(), Workspace: wsA, Kind: billing.KindTrueupComputed, OccurredAt: time.Now().UTC(), After: h.After, Status: billing.StatusPending, Key: tk,
				PlanKey: "team", UnitCents: 1000, Currency: "usd", AmountCents: &amt, PeriodStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	settle := func(key, st, ref string) error {
		return seatTx(e, t, wsA, func(ctx context.Context) error { return billing.PgSeatStore{}.SettleTrueup(ctx, wsA, key, st, ref) })
	}
	if err := settle(tk, "applied", "ii_1"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if err := settle(tk, "applied", "ii_1"); err != nil {
		t.Errorf("same settlement again: %v", err)
	}
	for name, err := range map[string]error{"other ref": settle(tk, "applied", "ii_2"), "other status": settle(tk, "skipped", ""), "seat row": settle("seat:a:s1", "applied", "x"),
		"unknown": settle("nope", "applied", "x"), "pending": settle(tk, "pending", "")} {
		if sqlState(err) != "22023" {
			t.Errorf("settle %s: %v, want 22023", name, err)
		}
	}
	if got := column(t, e, `SELECT status || ':' || external_ref FROM billing_events WHERE idempotency_key = $1`, tk); got[0] != "applied:ii_1" {
		t.Errorf("settled row: %v", got)
	}
	// no function can update a seat row, delete a row, or write a stale head or wrong arithmetic
	err = seatTx(e, t, wsA, func(ctx context.Context) error {
		q, _ := db.TxInfoFrom(ctx)
		_, err := q.Q.Exec(ctx, `SELECT billing.seat_ledger_append($1, NULL, gen_random_uuid(), 'stale', 'seat_added', now(), NULL, NULL, 100, 100, 'team', NULL, NULL, NULL, NULL, NULL, 'applied', NULL)`, wsA)
		return err
	})
	if sqlState(err) != "40001" {
		t.Errorf("stale head: %v, want 40001", err)
	}
	if n := column(t, e, `SELECT count(*)::text FROM pg_proc p WHERE p.pronamespace = 'billing'::regnamespace AND p.prosrc ~* '\mdelete\M|\mtruncate\M'`); n[0] != "0" {
		t.Errorf("a billing function deletes")
	}
}
