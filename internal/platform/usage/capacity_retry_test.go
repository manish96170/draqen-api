package usage_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// B06: a key admitted before a failed flush stays writable at the capacity bound, and increments are neither dropped nor reordered.
func TestFailedFlushKeepsAdmittedKeyWritable(t *testing.T) {
	s := newSink()
	r := newRig(t, nil)
	m, err := usage.New(usage.Deps{Sink: s, Clock: r.clk, Limits: limits{}, Notify: &notifier{}, MaxKeys: 1})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(bg, ws, "emails_sent", "", 5)
	s.err = errors.New("down")
	for i := 0; i < 3; i++ {
		if m.Flush(bg) == nil {
			t.Fatal("want error")
		}
		m.Add(bg, ws, "emails_sent", "", 1)
	}
	if m.Dropped() != 0 {
		t.Fatalf("dropped %d increments of an already admitted key", m.Dropped())
	}
	s.err = nil
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.UsedChecked(bg, ws, "emails_sent", ""); v != 8 {
		t.Fatalf("used %d, want 8", v)
	}
}
