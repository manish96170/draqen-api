package usage_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var bg = context.Background()

func TestAddValidationDropsAndCounts(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws, "nope", "", 1)
	r.m.Add(bg, ws, "emails_sent", "", 0)
	r.m.Add(bg, ws, "emails_sent", "", -5)
	r.m.Add(bg, [16]byte{}, "emails_sent", "", 1)
	r.m.Add(bg, ws, "storage_bytes", "", 1) // gauge metric through Add
	r.m.Gauge(bg, ws, "emails_sent", 1)     // counter metric through Gauge
	r.m.Add(bg, ws, "emails_sent", string(make([]byte, 201)), 1)
	if r.m.Dropped() != 7 {
		t.Fatalf("dropped = %d, want 7", r.m.Dropped())
	}
	if err := r.m.Flush(bg); err != nil || r.s.batchCount() != 0 {
		t.Fatalf("nothing valid was added, flush = %v batches %d", err, r.s.batchCount())
	}
}

func TestRowsSortedByPrimaryKeyAndMerged(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws2, "emails_sent", "b", 1)
	r.m.Add(bg, ws, "emails_sent", "z", 1)
	r.m.Add(bg, ws, "emails_sent", "a", 2)
	r.m.Add(bg, ws, "emails_sent", "a", 3)
	r.m.Add(bg, ws, "api_cost", "", 1)
	r.m.Gauge(bg, ws, "seats_active", 4)
	r.m.Gauge(bg, ws, "seats_active", 9)
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	rows := r.s.batches[0]
	want := []string{"api_cost", "emails_sent", "emails_sent", "seats_active", "emails_sent"}
	for i, w := range want {
		if rows[i].Metric != w {
			t.Fatalf("row %d = %s want %s: %+v", i, rows[i].Metric, w, rows)
		}
	}
	if rows[1].Dimension != "a" || rows[1].Value != 5 || rows[3].Value != 9 || rows[3].Kind != "gauge" {
		t.Fatalf("merge wrong: %+v", rows)
	}
}

func TestFullBufferDropsNeverBlocksNorGrows(t *testing.T) {
	r := newRig(t, func(d *usage.Deps) { d.MaxKeys = 2 })
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			r.m.Add(bg, ws, "emails_sent", string(rune('a'+i%26))+string(rune('a'+i/26%26)), 1)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Add blocked on a full buffer")
	}
	if _ = r.m.Flush(bg); len(r.s.batches[0]) != 2 || r.m.Dropped() < 900 {
		t.Fatalf("rows %d dropped %d", len(r.s.batches[0]), r.m.Dropped())
	}
}

func TestFailedFlushKeepsRowsAndDoesNotDoubleCount(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws, "emails_sent", "", 5)
	r.s.err = errors.New("db down")
	if err := r.m.Flush(bg); err == nil {
		t.Fatal("want error")
	}
	r.m.Add(bg, ws, "emails_sent", "", 2)
	r.s.err = nil
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.s.Total(bg, ws, t0, "emails_sent", ""); v != 7 {
		t.Fatalf("total = %d, want 7 (no loss, no double count)", v)
	}
	if err := r.m.Flush(bg); err != nil || r.s.batchCount() != 2 { // the failed rows are resent alone under their Batch, then the new ones
		t.Fatalf("third flush must be empty: %v %d", err, r.s.batchCount())
	}
}

func TestPeriodRollsOverWithTheClock(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws, "emails_sent", "", 1)
	r.clk.Set(time.Date(2026, 12, 1, 0, 0, 1, 0, time.UTC))
	r.m.Add(bg, ws, "emails_sent", "", 1)
	_ = r.m.Flush(bg)
	rows := r.s.batches[0]
	if len(rows) != 2 || rows[0].Period.Month() != 11 || rows[1].Period.Month() != 12 || rows[1].Period.Day() != 1 {
		t.Fatalf("periods: %+v", rows)
	}
}

func TestConcurrentAddFlushNoLoss(t *testing.T) {
	r := newRig(t, nil)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				r.m.Add(bg, ws, "emails_sent", "", 1)
				if j%100 == 0 {
					_ = r.m.Flush(bg)
				}
			}
		}()
	}
	wg.Wait()
	_ = r.m.Flush(bg)
	if v, _ := r.s.Total(bg, ws, t0, "emails_sent", ""); v != 4000 {
		t.Fatalf("total = %d, want 4000", v)
	}
}
