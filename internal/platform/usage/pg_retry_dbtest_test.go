//go:build dbtest

package usage_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func TestAmbiguousCommitReplaysWithoutASecondEventOrCount(t *testing.T) {
	s, d, fp := newCrossSink(t)
	m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: limit100{}})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(evCtx(), wsA, "rule_evaluations", "", 90)
	fp.commitLost = true
	if m.Flush(evCtx()) == nil {
		t.Fatal("want the ambiguous commit error")
	}
	fp.commitLost = false
	m.Add(evCtx(), wsA, "rule_evaluations", "", 5)
	if err := m.Flush(evCtx()); err != nil {
		t.Fatal(err)
	}
	if v := total(t, s, wsA, "rule_evaluations", ""); v != 95 {
		t.Fatalf("counted %d, want 95", v)
	}
	want(t, d, wsA, "usage_events", 2) // 80 from the replayed batch, 95 from the next
	want(t, d, wsA, "outbox", 2)
}

func TestFailedFlushKeepsLaterIncrementsInOrderAndRetries(t *testing.T) {
	s, _, fp := newCrossSink(t)
	m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: limit100{}, MaxKeys: 1})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(evCtx(), wsA, "emails_sent", "", 1)
	fp.failBegin = true
	for i := 0; i < 3; i++ {
		if m.Flush(evCtx()) == nil {
			t.Fatal("want failure")
		}
		m.Add(evCtx(), wsA, "emails_sent", "", 1)
	}
	m.Gauge(evCtx(), wsA, "storage_bytes", 7) // a new key over the bound is the only thing that may drop
	if m.Dropped() != 1 {
		t.Fatalf("dropped %d, want exactly the new key", m.Dropped())
	}
	fp.failBegin = false
	for i := 0; i < 2; i++ {
		if err := m.Flush(evCtx()); err != nil {
			t.Fatal(err)
		}
	}
	if v := total(t, s, wsA, "emails_sent", ""); v != 4 {
		t.Fatalf("stored %d, want 4", v)
	}
}
