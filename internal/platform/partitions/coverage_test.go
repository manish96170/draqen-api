package partitions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func day(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

// dailyRun is the partitions of one daily table from first (a day) to last (a day), both inclusive.
func dailyRun(first, last time.Time) []Span {
	t := Table{Parent: "outbox", Class: ClassS, Period: Daily}
	var out []Span
	for s := first; !s.After(last); s = t.Next(s) {
		out = append(out, Span{t.Name(s), s, t.Next(s)})
	}
	return out
}

var outbox = Table{Parent: "outbox", Class: ClassS, Period: Daily}

func TestCoverageCountsWholeDaysAheadOfNow(t *testing.T) {
	run := dailyRun(day(2026, 12, 1, 0), day(2026, 12, 22, 0)) // the bootstrap partitions end 2026-12-23 00:00
	for _, c := range []struct {
		now  time.Time
		days int
	}{
		{day(2026, 12, 9, 10), 13}, // 13.58 days
		{day(2026, 12, 9, 0), 14},  // exactly 14 days
		{day(2026, 12, 22, 12), 0}, // half a day
		{day(2026, 12, 23, 0), 0},  // nothing ahead: the end of the run is now
		{day(2026, 12, 24, 5), 0},  // beyond the run
		{day(2026, 11, 30, 23), 0}, // before the first partition: nothing contains now
	} {
		if got := coverOf(outbox, run, c.now); got.Days != c.days {
			t.Errorf("now %v: %d days, want %d", c.now, got.Days, c.days)
		}
	}
}

func TestCoverageStopsAtAGap(t *testing.T) {
	run := append(dailyRun(day(2026, 12, 1, 0), day(2026, 12, 10, 0)), dailyRun(day(2026, 12, 12, 0), day(2027, 1, 30, 0))...)
	if got := coverOf(outbox, run, day(2026, 12, 9, 0)); got.Days != 2 || !got.Until.Equal(day(2026, 12, 11, 0)) {
		t.Fatalf("a hole at 12-11 must end the coverage: %+v", got)
	}
}

func TestLowThresholdIs14DaysForDailyTablesOnly(t *testing.T) {
	run := dailyRun(day(2026, 12, 1, 0), day(2026, 12, 22, 0))
	if !coverOf(outbox, run, day(2026, 12, 9, 1)).Low() {
		t.Fatal("13 days is low")
	}
	if coverOf(outbox, run, day(2026, 12, 9, 0)).Low() {
		t.Fatal("exactly 14 days is not low")
	}
	monthly := Table{Parent: "change_log", Class: ClassS, Period: Monthly}
	if coverOf(monthly, nil, day(2026, 12, 9, 0)).Low() {
		t.Fatal("a monthly table is not alerted on")
	}
}

func TestExtendedHorizonIsNotLowAndMovesWithTheClock(t *testing.T) {
	now := clock.Fake(day(2026, 12, 22, 10))
	spans := outbox.Spans(now.Now())
	if got := coverOf(outbox, spans, now.Now()); got.Low() || got.Days < 30 || !got.Until.After(day(2026, 12, 23, 0)) {
		t.Fatalf("after the creator ran at 12-22: %+v", got)
	}
	now.Set(day(2027, 1, 10, 0))
	if got := coverOf(outbox, spans, now.Now()); !got.Low() {
		t.Fatalf("20 days later with no run: %+v", got)
	}
}

func TestLowCoverageErrorIsCodedAndNeverSilent(t *testing.T) {
	err := &Coded{Code: ErrLowCoverage.Code, Msg: "x"}
	if !errors.Is(err, ErrLowCoverage) || errors.Is(err, ErrLockTimeout) {
		t.Fatal("code match")
	}
	var _ CoverageAlert = func(context.Context, Cover) error { return nil }
}

func TestLockTimeoutIsClampedBelowStep(t *testing.T) {
	for _, c := range []struct{ lock, step, want time.Duration }{
		{0, 0, 2 * time.Second}, {5 * time.Second, 0, 5 * time.Second}, {time.Minute, 0, 5 * time.Second},
		{8 * time.Second, 4 * time.Second, 2 * time.Second}, {time.Second, 4 * time.Second, time.Second}, {0, time.Millisecond, time.Millisecond},
	} {
		cr := &Creator{LockTimeout: c.lock, Step: c.step}
		if got := cr.lockTimeout(); got != c.want || got >= cr.step() && cr.step() > time.Millisecond {
			t.Errorf("lock %v step %v: %v, want %v", c.lock, c.step, got, c.want)
		}
	}
}
