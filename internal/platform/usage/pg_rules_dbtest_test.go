//go:build dbtest

package usage_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// AddRulesInTx keys the row on the database's current UTC month, so the assertions read that month, never the fixed period of the other tests.
func totalNow(t *testing.T, s *usage.PgSink, ws uuid.UUID, dim string) int64 {
	t.Helper()
	n := time.Now().UTC()
	v, err := s.Total(bg, ws, time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC), "rule_evaluations", dim)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAddRulesInTxWritesTotalAndPerRuleAndRollsBack(t *testing.T) {
	s, d, _ := newPgSink(t)
	r1, r2 := uuid.MustParse("00000000-0000-4000-8000-0000000000a1"), uuid.MustParse("00000000-0000-4000-8000-0000000000a2")
	dbh := mustOpen(t, d)
	boom := errBoom
	err := dbh.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
		if err := usage.AddRulesInTx(ctx, tx, wsA, map[uuid.UUID]int64{r1: 3, r2: 4}, usage.RulePlan{}); err != nil {
			return err
		}
		return boom
	})
	if err != boom {
		t.Fatal(err)
	}
	if v := totalNow(t, s, wsA, "*"); v != 0 {
		t.Fatalf("a rolled back batch left %d", v)
	}
	for i := 0; i < 2; i++ {
		if err := dbh.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
			return usage.AddRulesInTx(ctx, tx, wsA, map[uuid.UUID]int64{r1: 3, r2: 4}, usage.RulePlan{})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if v := totalNow(t, s, wsA, ""); v != 14 {
		t.Fatalf("workspace total %d, want 14", v)
	}
	if v := totalNow(t, s, wsA, "rule:"+r1.String()); v != 6 {
		t.Fatalf("rule total %d, want 6", v)
	}
	err = dbh.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
		return usage.AddRulesInTx(ctx, tx, wsA, map[uuid.UUID]int64{r1: 1, r2: 0}, usage.RulePlan{})
	})
	if err == nil {
		t.Fatal("a zero count must be refused")
	}
	if v := totalNow(t, s, wsA, ""); v != 14 {
		t.Fatalf("refused input changed the total: %d", v)
	}
}

func mustOpen(t *testing.T, d *testkit.TestDB) db.DB {
	t.Helper()
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}
