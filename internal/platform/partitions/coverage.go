package partitions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// MinCoverageDays is the alert threshold: a daily table with fewer whole days of partitions ahead of now is low. The creator keeps 30 days and runs on every
// deploy, so under 14 means no deploy has run for about two weeks, and the bootstrap partitions are about to end.
const MinCoverageDays = 14

// ErrLowCoverage: a daily table has fewer than MinCoverageDays of partitions ahead of now.
var ErrLowCoverage = &Coded{Code: "partition_low_coverage"}

// Cover is how far one managed table is covered ahead of now: Until is the end of the unbroken run of partitions that contains now (now itself when none does),
// Days the whole days between the two.
type Cover struct {
	Parent string
	Period Period
	Days   int
	Until  time.Time
}

// Low reports whether the table is under the threshold; only daily tables are alerted on (a monthly table is covered three months ahead).
func (c Cover) Low() bool { return c.Period == Daily && c.Days < MinCoverageDays }

// CoverageAlert is called by ReportCoverage once per low table.
type CoverageAlert func(ctx context.Context, c Cover) error

const rangesSQL = `SELECT parent_table, range_from, range_to FROM partition_registry
  WHERE state = 'attached' AND range_from > '-infinity' AND range_to < 'infinity' ORDER BY parent_table, range_from`

// Coverage returns, for every registered table, the days of partition coverage left ahead of now. It reads only partition_registry.
func Coverage(ctx context.Context, q sender, clk clock.Clock) ([]Cover, error) {
	tables, err := Load(ctx, q)
	if err != nil {
		return nil, err
	}
	byParent := map[string][]Span{}
	err = eachRow(ctx, q, rangesSQL, nil, func(r pgx.Rows) error {
		var p string
		var s Span
		if err := r.Scan(&p, &s.From, &s.To); err != nil {
			return err
		}
		s.From, s.To = s.From.UTC(), s.To.UTC()
		byParent[p] = append(byParent[p], s)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("partitions: read the registry ranges: %w", err)
	}
	now := clk.Now().UTC()
	out := make([]Cover, 0, len(tables))
	for _, t := range tables {
		out = append(out, coverOf(t, byParent[t.Parent], now))
	}
	return out, nil
}

func coverOf(t Table, ranges []Span, now time.Time) Cover {
	until := coveredUntil(ranges, now)
	return Cover{Parent: t.Parent, Period: t.Period, Days: int(until.Sub(now) / (24 * time.Hour)), Until: until}
}

// coveredUntil walks the ranges (ordered by From) from the one containing now while each starts where the previous one ends.
func coveredUntil(ranges []Span, now time.Time) time.Time {
	end := now
	for _, s := range ranges {
		switch {
		case end.Equal(now) && !s.From.After(now) && s.To.After(now):
			end = s.To
		case end.After(now) && s.From.Equal(end):
			end = s.To
		}
	}
	return end
}

// ReportCoverage calls alert for every low daily table and returns them with one joined ErrLowCoverage error (and any alert error), so the tick fails and the
// metric is visible even without a callback.
func ReportCoverage(ctx context.Context, q sender, clk clock.Clock, alert CoverageAlert) ([]Cover, error) {
	all, err := Coverage(ctx, q, clk)
	if err != nil {
		return nil, err
	}
	var low []Cover
	var errs []error
	for _, c := range all {
		if !c.Low() {
			continue
		}
		low = append(low, c)
		errs = append(errs, &Coded{Code: ErrLowCoverage.Code, Msg: fmt.Sprintf("%s has %d days of partitions ahead (minimum %d); run `dq migrate partitions` with the owner role", c.Parent, c.Days, MinCoverageDays)})
		if alert != nil {
			if err := alert(ctx, c); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return low, errors.Join(errs...)
}
