package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// SeatJobDeps are the ports of the three seat jobs. Every field is required except Gauges handled by the service.
type SeatJobDeps struct {
	Svc      *SeatService
	Store    SeatStore
	Subs     SeatSubscriptions
	Config   SeatConfig
	Provider Provider
	Events   SeatEvents
	Runs     DailyRuns
	Clock    clock.Clock
	NewID    func() uuid.UUID
}

// RegisterSeatJobs registers the handlers of the three seeded job kinds; the registry is sealed by boot afterwards.
func RegisterSeatJobs(r jobs.Registry, d SeatJobDeps) error {
	if d.Svc == nil || d.Store == nil || d.Subs == nil || d.Config == nil || d.Provider == nil || d.Events == nil || d.Runs == nil || d.Clock == nil || d.NewID == nil {
		return fmt.Errorf("%w: seat jobs need every port", ErrInvalidInput)
	}
	r.Register(JobSeatSnapshot, d.SnapshotHandler)
	r.Register(JobProrationTrueup, d.TrueupHandler)
	r.Register(JobSyncSeatQuantity, d.SyncHandler)
	return nil
}

type seatJobPayload struct {
	Day         string `json:"day"`
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date %q", ErrInvalidInput, s)
	}
	return t, nil
}

func jobPayload(j jobs.Run) (seatJobPayload, error) {
	var p seatJobPayload
	if len(j.Payload) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return p, fmt.Errorf("%w: job payload", ErrInvalidInput)
	}
	return p, nil
}

// SnapshotHandler is billing.seat_snapshot: one workspace per job (RULE-17). The scheduler passes the UTC day that closes in the payload
// (day); without it the UTC day of now is used. The daily_job_runs claim makes a second run of the same day a no-op.
func (d SeatJobDeps) SnapshotHandler(ctx context.Context, j jobs.Run) error {
	p, err := jobPayload(j)
	if err != nil {
		return err
	}
	day := UTCDay(d.Clock.Now())
	if p.Day != "" {
		if day, err = parseDate(p.Day); err != nil {
			return err
		}
	}
	first, err := d.Runs.Claim(ctx, JobSeatSnapshot, j.Workspace, day)
	if err != nil || !first {
		return err
	}
	return d.Svc.SnapshotDay(ctx, j.Workspace, day, false)
}

// SyncHandler is billing.sync_seat_quantity (RULE-21): push ceil(billable) to the provider without proration. With basis peak it pushes the
// peak of the current period so far, so the quantity never decreases inside a period and resets when the next period starts. Hosted only.
func (d SeatJobDeps) SyncHandler(ctx context.Context, j jobs.Run) error {
	if hosted, err := d.Config.Hosted(ctx); err != nil || !hosted {
		return err
	}
	sub, err := d.Subs.Subscription(ctx, j.Workspace)
	if err != nil {
		return err
	}
	b, _, err := d.Svc.Billable(ctx, j.Workspace)
	if err != nil {
		return err
	}
	basis, err := d.Config.TrueupBasis(ctx)
	if err != nil {
		return err
	}
	qty := b.Quantity
	if basis == BasisPeak {
		now := d.Clock.Now()
		peak, err := d.Store.PeakBetween(ctx, j.Workspace, UTCDay(sub.PeriodStart), now.Add(time.Nanosecond))
		if err != nil {
			return err
		}
		pq, err := Quantity(peak)
		if err != nil {
			return err
		}
		qty = max(qty, pq)
	}
	if qty == sub.Quantity {
		return nil
	}
	head, err := d.Store.Head(ctx, j.Workspace)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("seat-qty:%s:%s:%d", j.Workspace, head.ID, qty)
	err = d.Provider.SetSeatQuantity(ctx, SeatUpdate{SubscriptionRef: sub.Ref, IdempotencyKey: key, Quantity: qty})
	if isUnsupported(err) {
		return nil
	}
	return err
}
