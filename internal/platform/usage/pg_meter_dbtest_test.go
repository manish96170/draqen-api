//go:build dbtest

package usage_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func TestReadErrorDeniesNeverZero(t *testing.T) {
	s, _, fp := newPgSink(t)
	m := newMeter(t, s, clock.Fake(t0))
	fp.failBegin = true
	if v, err := m.UsedChecked(bg, wsA, "emails_sent", ""); err == nil || v != 0 {
		t.Fatalf("UsedChecked must return the error: %d %v", v, err)
	}
	if v := m.Used(bg, wsA, "emails_sent", ""); v != math.MaxInt64 {
		t.Fatalf("Used on a read error must be exhausted, got %d", v)
	}
	if _, err := s.Total(bg, wsA, period, "emails_sent", ""); err == nil {
		t.Fatal("Total swallowed the error")
	}
	fp.failBegin = false
	if v := m.Used(bg, wsA, "emails_sent", ""); v != 0 {
		t.Fatalf("recovered read: %d", v)
	}
}

func TestCancelledReadIsAnErrorNotZero(t *testing.T) {
	s, _, _ := newPgSink(t)
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if v, err := s.Total(ctx, wsA, period, "emails_sent", ""); err == nil {
		t.Fatalf("cancelled read returned %d without error", v)
	}
	if err := s.Upsert(ctx, []usage.Row{row(wsA, "emails_sent", "", "counter", 1, "c")}); err == nil {
		t.Fatal("cancelled upsert succeeded")
	}
}

func TestTwoWorkspacesAreIsolated(t *testing.T) {
	s, d, _ := newPgSink(t)
	if err := s.Upsert(bg, []usage.Row{row(wsA, "emails_sent", "", "counter", 5, "i"), row(wsB, "emails_sent", "", "counter", 9, "i")}); err != nil {
		t.Fatal(err)
	}
	if total(t, s, wsA, "emails_sent", "") != 5 || total(t, s, wsB, "emails_sent", "") != 9 {
		t.Fatal("totals mixed up")
	}
	// one batch id, two receipts: each workspace has its own receipt row
	tx, err := d.Pool().Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	if _, err := tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, wsB.String()); err != nil {
		t.Fatal(err)
	}
	var seen, receipts int
	if err := tx.QueryRow(bg, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FROM usage_counters`, wsA).Scan(&seen, new(int)); err != nil || seen != 0 {
		t.Fatalf("workspace B reads A's counters: %d %v", seen, err)
	}
	if err := tx.QueryRow(bg, `SELECT count(*) FROM idempotency_keys WHERE scope = 'usage.flush'`).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatalf("receipts visible to B: %d %v", receipts, err)
	}
	if _, err := tx.Exec(bg, `SAVEPOINT x`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `INSERT INTO usage_counters (workspace_id, metric, period_start, kind, value) VALUES ($1, 'emails_sent', '2026-11-01', 'counter', 1)`, wsA); err == nil {
		t.Fatal("workspace B wrote a row of workspace A")
	}
}

func TestPeriodUsesUTCInANonUTCSession(t *testing.T) {
	s, d, fp := newPgSink(t)
	fp.zone = "Pacific/Kiritimati" // UTC+14: it is already December there
	clk := clock.Fake(time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC))
	m := newMeter(t, s, clk)
	m.Add(bg, wsA, "emails_sent", "", 1)
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 1 {
		t.Fatalf("November hour 23:30 UTC stored under another month: total %d", v)
	}
	tx, _ := d.Pool().Begin(bg)
	defer tx.Rollback(bg)
	tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
	var p string
	if err := tx.QueryRow(bg, `SELECT period_start::text FROM usage_counters WHERE metric = 'emails_sent'`).Scan(&p); err != nil || p != "2026-11-01" {
		t.Fatalf("period_start %q %v", p, err)
	}
}

func TestRuleEvaluationsAreExactInTheCallersTransaction(t *testing.T) {
	s, d, fp := newPgSink(t)
	fp.zone = "Pacific/Kiritimati"
	count := func() int64 {
		var v int64
		tx, _ := d.Pool().Begin(bg)
		defer tx.Rollback(bg)
		tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
		if err := tx.QueryRow(bg, `SELECT coalesce(sum(value), 0) FROM usage_counters WHERE metric = 'rule_evaluations'
			AND period_start = date_trunc('month', now() AT TIME ZONE 'UTC')::date`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	run := func(commit bool) {
		err := fp.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
			for i := 0; i < 3; i++ {
				if err := usage.AddInTx(ctx, tx, wsA, 2); err != nil {
					return err
				}
			}
			if !commit {
				return errBoom
			}
			return nil
		})
		if commit != (err == nil) {
			t.Fatalf("commit=%v err=%v", commit, err)
		}
	}
	run(false)
	if count() != 0 {
		t.Fatal("rolled back evaluations were counted")
	}
	run(true)
	run(true)
	if count() != 12 {
		t.Fatalf("count %d, want 12", count())
	}
	if usage.AddInTx(bg, nil, uuid.Nil, 1) == nil || usage.AddInTx(bg, nil, wsA, 0) == nil {
		t.Fatal("invalid arguments accepted")
	}
	_ = s
	_ = testkit.NewDB
}
