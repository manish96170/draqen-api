package billing

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// SeatDeps are the ports of the seat service. Every field is required.
type SeatDeps struct {
	Counter  SeatCounter
	Settings SeatSettingsStore
	Store    SeatStore
	Events   SeatEvents
	Jobs     SeatJobs
	Gauges   SeatGauges // optional
	Clock    clock.Clock
	NewID    func() uuid.UUID
}

// SyncDebounce is the debounce of billing.sync_seat_quantity per workspace (RULE-21).
const SyncDebounce = 60 * time.Second

// SeatService is the seat ledger (F25 2.2): the billable count and the idempotent record of seat changes.
type SeatService struct{ d SeatDeps }

// NewSeatService checks the ports; a missing one is a start-up mistake.
func NewSeatService(d SeatDeps) (*SeatService, error) {
	if d.Counter == nil || d.Settings == nil || d.Store == nil || d.Events == nil || d.Jobs == nil || d.Clock == nil || d.NewID == nil {
		return nil, fmt.Errorf("%w: seat service needs every port", ErrInvalidInput)
	}
	return &SeatService{d: d}, nil
}

// Billable counts the seats of ws now and applies its policy.
func (s *SeatService) Billable(ctx context.Context, ws uuid.UUID) (BillableSeats, SeatSettings, error) {
	set, err := s.d.Settings.Settings(ctx, ws)
	if err != nil {
		return BillableSeats{}, set, err
	}
	c, err := s.d.Counter.CountSeats(ctx, ws)
	if err != nil {
		return BillableSeats{}, set, err
	}
	b, err := ComputeBillable(c, set.Policy, set.Weights)
	return b, set, err
}

// SeatKind maps a seat.changed cause to a ledger kind. A type or weight change is an add or a remove by the sign of the delta.
func SeatKind(cause string, delta Seats) (string, error) {
	switch cause {
	case "joined", "claimed":
		return KindSeatAdded, nil
	case "unsuspended":
		return KindSeatReactivated, nil
	case "suspended":
		return KindSeatSuspended, nil
	case "removed", "expired":
		return KindSeatRemoved, nil
	case "policy_changed":
		return KindPolicyChanged, nil
	case "type_weight_changed":
		if delta < 0 {
			return KindSeatRemoved, nil
		}
		return KindSeatAdded, nil
	}
	return "", fmt.Errorf("%w: seat cause %q", ErrSeatPayload, cause)
}

// SeatKey is the ledger idempotency key (RULE-18): one row per member event, however often it is delivered.
func SeatKey(ev SeatEvent) string { return "seat:" + ev.UserID.String() + ":" + ev.EventID.String() }

// RecordChange writes one ledger row for a member event, idempotent on SeatKey, in the caller's transaction. Dedupe, head read, seat count and
// insert are one atomic store operation (AppendAtHead). seats_after is always recomputed
// from the live count and the ledger head, so duplicated or reordered events never double count. A positive or negative delta also stages
// seat.changed and a debounced sync job; a replay does neither.
func (s *SeatService) RecordChange(ctx context.Context, ev SeatEvent) error {
	if ev.Workspace == uuid.Nil || ev.EventID == uuid.Nil || ev.UserID == uuid.Nil {
		return fmt.Errorf("%w: workspace, event and user ids are required", ErrSeatPayload)
	}
	var bill BillableSeats
	res, err := s.d.Store.AppendAtHead(ctx, ev.Workspace, SeatKey(ev), func(head LedgerHead) (LedgerRow, error) {
		b, set, err := s.Billable(ctx, ev.Workspace)
		if err != nil {
			return LedgerRow{}, err
		}
		bill = b
		delta := b.Seats - head.After
		kind, err := SeatKind(ev.Cause, delta)
		if err != nil {
			return LedgerRow{}, err
		}
		at := ev.OccurredAt
		if at.IsZero() {
			at = s.d.Clock.Now()
		}
		return LedgerRow{ID: s.d.NewID(), Workspace: ev.Workspace, UserID: ev.UserID, SourceEventID: ev.EventID, Kind: kind, MemberType: ev.MemberType,
			PlanKey: set.PlanKey, Status: StatusApplied, Key: SeatKey(ev), OccurredAt: at.UTC(), Delta: delta, After: b.Seats}, nil
	})
	if err != nil || res.Existing {
		return err
	}
	if res.Row.Delta == 0 && res.Row.Kind != KindPolicyChanged {
		return nil
	}
	return s.announce(ctx, res.Row, res.Before.After, bill, ev.Cause)
}

func (s *SeatService) announce(ctx context.Context, r LedgerRow, before Seats, b BillableSeats, cause string) error {
	err := s.d.Events.Emit(ctx, SeatEventOut{Workspace: r.Workspace, Type: "seat.changed", Key: r.Key, Payload: map[string]any{
		"user_id": r.UserID, "member_type": r.MemberType, "delta_units": r.Delta.Number(), "seats_before": before.Number(),
		"seats_after": r.After.Number(), "billable_seats": r.After.Number(), "seat_policy": b.Policy, "cause": cause}})
	if err != nil {
		return err
	}
	return s.d.Jobs.Enqueue(ctx, JobSyncSeatQuantity, r.Workspace, map[string]any{"workspace_id": r.Workspace}, "sync-seat:"+r.Workspace.String(), SyncDebounce)
}

// SetPolicy changes the seat policy: it writes the settings, a policy_changed ledger row, seat.changed cause policy_changed and an immediate
// snapshot (RULE-16). The same policy and weights again is a no-op. eventID is the caller's idempotency id of this change, by the actor.
func (s *SeatService) SetPolicy(ctx context.Context, ws, by, eventID uuid.UUID, policy string, weights SeatWeights) error {
	if _, err := ComputeBillable(SeatCounts{}, policy, weights); err != nil {
		return err
	}
	cur, err := s.d.Settings.Settings(ctx, ws)
	if err != nil {
		return err
	}
	if cur.Policy == policy && sameWeights(cur.Weights, weights) {
		return nil
	}
	if err := s.d.Settings.SetSettings(ctx, ws, SeatSettings{PlanKey: cur.PlanKey, Policy: policy, Weights: weights}); err != nil {
		return err
	}
	if err := s.RecordChange(ctx, SeatEvent{Workspace: ws, EventID: eventID, UserID: by, Cause: "policy_changed"}); err != nil {
		return err
	}
	return s.SnapshotDay(ctx, ws, s.d.Clock.Now(), true)
}

func sameWeights(a, b SeatWeights) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
