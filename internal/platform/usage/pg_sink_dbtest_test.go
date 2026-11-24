//go:build dbtest

package usage_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var (
	wsA    = uuid.MustParse("0000000a-0000-4000-8000-000000000001")
	wsB    = uuid.MustParse("0000000b-0000-4000-8000-000000000002")
	period = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
)

func newPgSink(t *testing.T) (*usage.PgSink, *testkit.TestDB, *faultPool) {
	t.Helper()
	d := testkit.NewDB(t)
	d.OwnerExec(t, standIn)
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	fp := &faultPool{DB: dbh}
	s, err := usage.NewPgSink(fp)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, fp
}

func row(ws uuid.UUID, metric, dim, kind string, v int64, batch string) usage.Row {
	return usage.Row{Workspace: ws, Metric: metric, Period: period, Dimension: dim, Kind: kind, Value: v, Batch: batch}
}

func total(t *testing.T, s *usage.PgSink, ws uuid.UUID, metric, dim string) int64 {
	t.Helper()
	v, err := s.Total(bg, ws, period, metric, dim)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestUpsertAddsCountersSetsGaugesAndSumsDimensions(t *testing.T) {
	s, _, _ := newPgSink(t)
	rows := []usage.Row{row(wsA, "ai_tokens_in", "provider:x", "counter", 5, "b1"), row(wsA, "ai_tokens_in", "provider:y", "counter", 7, "b1"),
		row(wsA, "storage_bytes", "", "gauge", 100, "b1")}
	if err := s.Upsert(bg, rows); err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert(bg, []usage.Row{row(wsA, "ai_tokens_in", "provider:x", "counter", 3, "b2"), row(wsA, "storage_bytes", "", "gauge", 40, "b2")}); err != nil {
		t.Fatal(err)
	}
	if v := total(t, s, wsA, "ai_tokens_in", "provider:x"); v != 8 {
		t.Fatalf("counter adds: %d", v)
	}
	if v := total(t, s, wsA, "ai_tokens_in", "*"); v != 15 {
		t.Fatalf("sum over dimensions: %d", v)
	}
	if v := total(t, s, wsA, "storage_bytes", ""); v != 40 {
		t.Fatalf("gauge sets: %d", v)
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 0 {
		t.Fatalf("missing row is 0: %d", v)
	}
}

func TestReplayedBatchCountsOnceAndReusedIDIsRefused(t *testing.T) {
	s, _, _ := newPgSink(t)
	rows := []usage.Row{row(wsA, "emails_sent", "", "counter", 7, "same")}
	for i := 0; i < 3; i++ {
		if err := s.Upsert(bg, rows); err != nil {
			t.Fatal(err)
		}
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 7 {
		t.Fatalf("replay counted %d, want 7", v)
	}
	if err := s.Upsert(bg, []usage.Row{row(wsA, "emails_sent", "", "counter", 9, "same")}); err == nil {
		t.Fatal("a batch id reused with other rows must be refused")
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 7 {
		t.Fatalf("refused batch changed the total: %d", v)
	}
}

func TestAmbiguousCommitCountsOnceThroughTheMeter(t *testing.T) {
	s, _, fp := newPgSink(t)
	clk := clock.Fake(t0)
	m := newMeter(t, s, clk)
	m.Add(bg, wsA, "emails_sent", "", 5)
	fp.commitLost = true
	if err := m.Flush(bg); err == nil {
		t.Fatal("want the ambiguous commit error")
	}
	m.Add(bg, wsA, "emails_sent", "", 2)
	fp.commitLost = false
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 7 {
		t.Fatalf("ambiguous commit counted %d, want 7 (not 12)", v)
	}
}

func TestCrashBeforeCommitLosesNothingAndCountsOnce(t *testing.T) {
	s, _, fp := newPgSink(t)
	m := newMeter(t, s, clock.Fake(t0))
	m.Add(bg, wsA, "emails_sent", "", 5)
	m.Add(bg, wsB, "emails_sent", "", 4)
	fp.commitCrash = true
	if err := m.Flush(bg); err == nil {
		t.Fatal("want error")
	}
	fp.commitCrash = false
	if total(t, s, wsA, "emails_sent", "") != 0 || total(t, s, wsB, "emails_sent", "") != 0 {
		t.Fatal("a rolled back flush left rows")
	}
	if v, err := m.UsedChecked(bg, wsA, "emails_sent", ""); err != nil || v != 5 {
		t.Fatalf("unflushed rows stay visible: %d %v", v, err)
	}
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if total(t, s, wsA, "emails_sent", "") != 5 || total(t, s, wsB, "emails_sent", "") != 4 {
		t.Fatal("retry must store each workspace once")
	}
}

func TestPartialFailureReplaysEachWorkspaceOnce(t *testing.T) {
	s, _, fp := newPgSink(t)
	rows := []usage.Row{row(wsA, "emails_sent", "", "counter", 5, "p"), row(wsB, "emails_sent", "", "counter", 4, "p")}
	fp.failFrom = 2 // workspace A commits, workspace B fails before it starts
	if err := s.Upsert(bg, rows); err == nil {
		t.Fatal("want error")
	}
	fp.failFrom = 0
	if err := s.Upsert(bg, rows); err != nil {
		t.Fatal(err)
	}
	if total(t, s, wsA, "emails_sent", "") != 5 || total(t, s, wsB, "emails_sent", "") != 4 {
		t.Fatalf("replay: A=%d B=%d, want 5 and 4", total(t, s, wsA, "emails_sent", ""), total(t, s, wsB, "emails_sent", ""))
	}
}
