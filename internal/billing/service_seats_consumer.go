package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// SeatConsumerName and SeatConsumerQueue register the consumer on events-config (F25 8.5: no dedicated queue).
const (
	SeatConsumerName  = "billing.seats"
	SeatConsumerQueue = "events-config"
)

// seatCauses are the member events this consumer handles: exactly the ones the catalogue routes to events-config (marker CI) today.
// member.joined and member.placeholder_claimed (topic events-webhooks only) and member.type_changed (not in the catalogue; the addenda say
// "ignore", member_type is immutable) are NOT listed: they are never delivered to this queue, so advertising them would be dead code. They join
// this table when the catalogue gains the CI marker (see the PR body). Until then the live count still moves the ledger on the next delivered event
// and the daily snapshot is the ground truth.
var seatCauses = map[string]string{
	"member.suspended":   "suspended",
	"member.unsuspended": "unsuspended",
	"member.removed":     "removed",
}

// SeatEventTypes lists the event types the consumer handles, sorted.
func SeatEventTypes() []string {
	out := make([]string, 0, len(seatCauses))
	for t := range seatCauses {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// SeatConsumer turns identity member events into ledger rows (F25 section 5, RULE-18). The envelope id is the dedupe id: a redelivery finds its
// ledger key and changes nothing.
type SeatConsumer struct{ svc *SeatService }

var _ events.Consumer = (*SeatConsumer)(nil)

// NewSeatConsumer returns the consumer of svc.
func NewSeatConsumer(svc *SeatService) *SeatConsumer { return &SeatConsumer{svc: svc} }

func (*SeatConsumer) Name() string  { return SeatConsumerName }
func (*SeatConsumer) Queue() string { return SeatConsumerQueue }

type seatPayload struct {
	UserID     uuid.UUID `json:"user_id"`
	MemberType string    `json:"member_type"`
	Member     *struct {
		UserID     uuid.UUID `json:"user_id"`
		MemberType string    `json:"member_type"`
	} `json:"member"`
}

// Handle ignores every other event type (including its own seat.changed). A payload it cannot read is permanent (dead letter), a store error is
// returned so the dispatcher retries the whole delivery.
func (c *SeatConsumer) Handle(ctx context.Context, env events.Envelope) error {
	cause, ok := seatCauses[env.Type]
	if !ok {
		return nil
	}
	var p seatPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("%w: %w: %s", events.ErrPermanent, ErrSeatPayload, env.Type)
	}
	if p.Member != nil {
		p.UserID, p.MemberType = p.Member.UserID, p.Member.MemberType
	}
	if p.UserID == uuid.Nil || env.ID == uuid.Nil || env.WorkspaceID == uuid.Nil {
		return fmt.Errorf("%w: %w: %s without ids", events.ErrPermanent, ErrSeatPayload, env.Type)
	}
	return c.svc.RecordChange(ctx, SeatEvent{Workspace: env.WorkspaceID, EventID: env.ID, UserID: p.UserID,
		MemberType: p.MemberType, Cause: cause, OccurredAt: env.OccurredAt})
}
