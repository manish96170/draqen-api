package billing

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// UTCDay truncates t to its UTC calendar day.
func UTCDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// SnapshotDay writes the seat_snapshots row of one UTC day from the live counts, the policy and the day's peak (RULE-17), and sets the gauges
// seats_active (holders of any member type) and seats_billed (ceil of the billable seats). A policy change keeps the day's row but replaces
// the peak (a peak under the old policy is not comparable), the daily run later overwrites the counts and keeps the greater peak.
func (s *SeatService) SnapshotDay(ctx context.Context, ws uuid.UUID, day time.Time, policyChanged bool) error {
	day = UTCDay(day)
	b, set, err := s.Billable(ctx, ws)
	if err != nil {
		return err
	}
	peak := b.Seats
	if !policyChanged {
		p, err := s.d.Store.PeakBetween(ctx, ws, day, day.AddDate(0, 0, 1))
		if err != nil {
			return err
		}
		peak = max(peak, p)
	}
	snap := Snapshot{Workspace: ws, Day: day, Counts: b.Counts, Billable: b.Seats, Peak: peak, Policy: set.Policy, Weights: b.Weights, PolicyChanged: policyChanged}
	if err := s.d.Store.PutSnapshot(ctx, snap); err != nil {
		return err
	}
	if s.d.Gauges == nil {
		return nil
	}
	holders := int64(b.Counts.Internal) + int64(b.Counts.Customer) + int64(b.Counts.Guest)
	if err := s.d.Gauges.SetGauge(ctx, ws, "seats_active", holders); err != nil {
		return fmt.Errorf("seats_active gauge: %w", err)
	}
	return s.d.Gauges.SetGauge(ctx, ws, "seats_billed", int64(b.Quantity))
}
