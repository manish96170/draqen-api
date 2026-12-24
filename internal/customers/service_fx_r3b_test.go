package customers

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestOverflowBoundaries(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"EUR": "1", "XXX": "1"}, "")
	_ = tb
	one := mustTable(t, "USD", map[string]string{"EUR": "1"}, "")
	for _, c := range []int64{math.MaxInt64, math.MinInt64, math.MaxInt64 - 1, math.MinInt64 + 1} {
		if v, err := one.Convert(c, "EUR"); err != nil || v != c {
			t.Errorf("%d: %d %v", c, v, err)
		}
	}
	half := mustTable(t, "USD", map[string]string{"EUR": "0.5"}, "")
	for _, c := range []int64{math.MaxInt64, math.MinInt64} {
		if _, err := half.Convert(c, "EUR"); !errors.Is(err, ErrOverflow) {
			t.Errorf("%d: %v", c, err)
		}
	}
	if v, err := half.Convert(math.MaxInt64/2, "EUR"); err != nil || v != math.MaxInt64/2*2 {
		t.Errorf("%d %v", v, err)
	}
	// 2^62 doubles to 2^63: one past MaxInt64
	if _, err := half.Convert(1<<62, "EUR"); !errors.Is(err, ErrOverflow) {
		t.Errorf("2^62: %v", err)
	}
	if v, err := half.Convert(1<<62-1, "EUR"); err != nil || v != 1<<63-2 {
		t.Errorf("%d %v", v, err)
	}
	// MinInt64 itself is exactly representable: 0.5 turned the other way
	two := mustTable(t, "USD", map[string]string{"EUR": "2"}, "")
	if v, err := two.Convert(math.MinInt64, "EUR"); err != nil || v != math.MinInt64/2 {
		t.Errorf("%d %v", v, err)
	}
}

// Inline and background agree: the same input gives the same base and stamp, an overflow raises no missing-rate notice, a missing rate does.
func TestInlineAndBackgroundOutcomeParity(t *testing.T) {
	for name, c := range map[string]struct {
		cents    int64
		cur      string
		wantBase bool
		notices  int
	}{"ok": {900, "EUR", true, 0}, "overflow": {math.MaxInt64, "EUR", false, 0}, "missing": {900, "GBP", false, 1}} {
		rates := map[string]string{"EUR": "0.00000001"}
		if name == "ok" {
			rates["EUR"] = "0.9"
		}
		f := newFakeFX("USD")
		tableOf(t, f, "USD", rates)
		s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
		cur, arr := c.cur, c.cents
		w := Customer{ID: uuid.New(), WorkspaceID: wsRebase, ARRCents: &arr, Currency: &cur}
		if err := s.rebase(context.Background(), &testkit.Tx{}, &w, false); err != nil {
			t.Fatalf("%s: inline: %v", name, err)
		}
		g := newFakeFX("USD")
		tableOf(t, g, "USD", rates)
		g.Custs = []*fakeCust{{ID: uuid.New(), ARR: &arr, Cur: cur}}
		if err := rebaseJob(t, g, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil {
			t.Fatalf("%s: job: %v", name, err)
		}
		b := g.Custs[0]
		if (w.ARRBaseCents != nil) != c.wantBase || (b.Base != nil) != c.wantBase || w.ARRBaseFX == nil || b.Ver == nil || *w.ARRBaseFX != *b.Ver {
			t.Errorf("%s: inline %v/%v background %v/%v", name, w.ARRBaseCents, w.ARRBaseFX, b.Base, b.Ver)
		}
		if w.ARRBaseCents != nil && *w.ARRBaseCents != *b.Base {
			t.Errorf("%s: values differ", name)
		}
		if len(f.Notices) != c.notices || len(g.Notices) != c.notices {
			t.Errorf("%s: notices inline %d background %d, want %d", name, len(f.Notices), len(g.Notices), c.notices)
		}
	}
}

// The overflow count is reported once, from committed batches only: a batch whose apply fails is rolled back and retried without double counting.
func TestOverflowReportExcludesRolledBackBatches(t *testing.T) {
	f := newFakeFX("USD")
	f.Custs = []*fakeCust{{ID: uuid.MustParse("10000000-0000-4000-8000-000000000001"), ARR: i64(math.MaxInt64), Cur: "EUR"},
		{ID: uuid.MustParse("10000000-0000-4000-8000-000000000002"), ARR: i64(math.MaxInt64), Cur: "EUR"}}
	tableOf(t, f, "USD", map[string]string{"EUR": "0.5"})
	total, calls := 0, 0
	j := rebaseJob(t, f, 1)
	j.Report = func(n int) { total += n; calls++ }
	f.FailAfter = 2 // the second batch fails to apply
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err == nil {
		t.Fatal("expected the failure")
	}
	if total != 1 || calls != 1 {
		t.Fatalf("after the failed run: reported %d in %d calls, want 1 (the committed batch only)", total, calls)
	}
	f.FailAfter = 0
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("total %d, want 2 (each row once)", total)
	}
}
