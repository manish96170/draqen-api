//go:build dbtest

package usage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// M01: after an ambiguous commit the database holds 5 and the failed batch still holds 5; a read must not report 10.
func TestUsedAfterAmbiguousCommitIsNotDoubleCounted(t *testing.T) {
	s, _, fp := newPgSink(t)
	m := newMeter(t, s, clock.Fake(t0))
	m.Add(bg, wsA, "emails_sent", "", 5)
	fp.commitLost = true
	if m.Flush(bg) == nil {
		t.Fatal("want the ambiguous commit error")
	}
	fp.commitLost = false
	if v, err := m.UsedChecked(bg, wsA, "emails_sent", ""); err != nil || v != 5 {
		t.Fatalf("used %d (%v), want 5", v, err)
	}
	if total(t, s, wsA, "emails_sent", "") != 5 {
		t.Fatal("the replay must not count twice")
	}
}

// M01: while the replay cannot resolve the doubt the read fails closed.
func TestUsedFailsClosedWhileTheBatchIsUnresolved(t *testing.T) {
	s, _, fp := newPgSink(t)
	m := newMeter(t, s, clock.Fake(t0))
	m.Add(bg, wsA, "emails_sent", "", 5)
	fp.commitLost = true
	_ = m.Flush(bg)
	fp.failBegin, fp.commitLost = true, false
	if _, err := m.UsedChecked(bg, wsA, "emails_sent", ""); err == nil {
		t.Fatal("an unresolved ambiguous batch must be an error, not a number")
	}
}

// M02: two rows and one row with a delimiter-bearing dimension must not share a hash.
func TestReceiptHashIsInjective(t *testing.T) {
	s, _, _ := newPgSink(t)
	two := []usage.Row{row(wsA, "emails_sent", "x", "counter", 1, "h"), row(wsA, "emails_sent", "y", "counter", 1, "h")}
	one := []usage.Row{row(wsA, "emails_sent", "x|counter|1|emails_sent|2026-11-01|y", "counter", 1, "h")}
	if err := s.Upsert(bg, two); err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert(bg, one); err == nil {
		t.Fatal("different rows under one batch id were accepted as a replay")
	}
}

// M08: a request transaction fence on the caller's context must not reach the independent flush transaction.
func TestFlushIgnoresACallersTxFence(t *testing.T) {
	s, _, _ := newPgSink(t)
	ctx := db.WithTxFence(bg, func(context.Context, db.Tx) error { return errors.New("request fence ran") })
	if err := s.Upsert(ctx, []usage.Row{row(wsA, "emails_sent", "", "counter", 1, "f")}); err != nil {
		t.Fatalf("flush inherited the request fence: %v", err)
	}
}

// M03: the receipt outlives the 10 minute idempotency purge by far (the recovery horizon of an ambiguous batch).
func TestReceiptSurvivesThePurgeHorizon(t *testing.T) {
	s, d, _ := newPgSink(t)
	if err := s.Upsert(bg, []usage.Row{row(wsA, "emails_sent", "", "counter", 1, "r")}); err != nil {
		t.Fatal(err)
	}
	var keep bool
	tx, err := d.Pool().Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err := tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(bg, `SELECT expires_at > now() + interval '7 days' FROM idempotency_keys WHERE scope = 'usage.flush' AND key = 'r'`).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	if !keep {
		t.Fatal("receipt expires within the purge horizon: a late replay would count twice")
	}
}
