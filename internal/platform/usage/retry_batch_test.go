package usage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// recSink records every attempt, including failed ones, and dedupes on Batch like a database receipt would.
type recSink struct {
	attempts [][]usage.Row
	fail     bool
	seen     map[string]bool
	total    int64
}

func (s *recSink) Upsert(_ context.Context, rows []usage.Row) error {
	s.attempts = append(s.attempts, append([]usage.Row(nil), rows...))
	if s.fail {
		return errors.New("ambiguous")
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if !s.seen[rows[0].Batch] {
		s.seen[rows[0].Batch] = true
		for _, r := range rows {
			s.total += r.Value
		}
	}
	return nil
}

func (s *recSink) Total(context.Context, uuid.UUID, time.Time, string, string) (int64, error) {
	return s.total, nil
}

func TestRetryResendsTheSameRowsUnderTheSameBatch(t *testing.T) {
	rs := &recSink{}
	r := newRig(t, nil)
	m, err := usage.New(usage.Deps{Sink: rs, Clock: r.clk, Limits: limits{}, Notify: &notifier{}})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(bg, ws, "emails_sent", "", 5)
	rs.fail = true
	if m.Flush(bg) == nil {
		t.Fatal("want error")
	}
	m.Add(bg, ws, "emails_sent", "", 2)
	if m.Flush(bg) == nil {
		t.Fatal("still failing")
	}
	rs.fail = false
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	a := rs.attempts
	if len(a) != 4 || a[0][0].Batch == "" || a[0][0].Batch != a[1][0].Batch || a[0][0].Value != 5 || a[1][0].Value != 5 {
		t.Fatalf("a retry must resend the failed rows unchanged: %+v", a)
	}
	if a[3][0].Value != 2 || a[3][0].Batch == a[0][0].Batch || rs.total != 7 {
		t.Fatalf("new increments travel in a new batch: %+v total %d", a, rs.total)
	}
	if v, _ := m.UsedChecked(bg, ws, "emails_sent", ""); v != 7 {
		t.Fatalf("used %d", v)
	}
}
