package customers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Consumer name and queue. The queue is a PLACEHOLDER (lane A: event routing for the health consumer, as for the counters); the consumer is not registered.
const (
	HealthConsumerName  = "customers.health"
	HealthConsumerQueue = "events-config"
)

// HealthTouch is what an event means for the health score: the customer whose recompute to queue.
type HealthTouch struct{ Customer uuid.UUID }

// ExtractHealth is pure and reads only the envelope: issue_sla.breached names its customer through the envelope scope (issues without a customer are
// resolved by the counters consumer's port, not here: a breach without a scoped customer is ignored), csat_response.submitted through response.customer_id.
// ok is false for other types and for events without a customer; err for a payload it cannot read.
func ExtractHealth(env events.Envelope) (t HealthTouch, ok bool, err error) {
	switch env.Type {
	case "issue_sla.breached":
		id := env.Meta.Scope.CustomerID
		return HealthTouch{Customer: id}, id != uuid.Nil, nil
	case "csat_response.submitted":
		var b struct {
			Response *struct {
				CustomerID json.RawMessage `json:"customer_id"` // absent is malformed; an explicit null is a response without a customer
			} `json:"response"`
		}
		if len(env.Payload) == 0 {
			return t, false, fmt.Errorf("empty payload")
		}
		if err = json.Unmarshal(env.Payload, &b); err != nil {
			return t, false, err
		}
		if b.Response == nil || b.Response.CustomerID == nil {
			return t, false, fmt.Errorf("csat_response.submitted without response.customer_id")
		}
		var id *uuid.UUID
		if err = json.Unmarshal(b.Response.CustomerID, &id); err != nil {
			return t, false, err
		}
		if id == nil || *id == uuid.Nil {
			return t, false, nil
		}
		return HealthTouch{Customer: *id}, true, nil
	}
	return t, false, nil
}

// HealthConsumer queues ONE delayed recompute per event and customer (RULE-33), keyed by the event id: per-event delayed processing, NOT a true 10-minute
// coalescing (a fenced debounce is a lane A item). The enqueue port is the one of the counters consumer (HealthRecomputeEnqueuer, atomic-enqueue adapter:
// lane A); it must use HealthJobOpts and HealthPayloadFor. Fails closed without the port or without a customer on a type it handles.
type HealthConsumer struct{ Health HealthRecomputeEnqueuer }

var _ events.Consumer = (*HealthConsumer)(nil)

func (*HealthConsumer) Name() string  { return HealthConsumerName }
func (*HealthConsumer) Queue() string { return HealthConsumerQueue }

func (c *HealthConsumer) Handle(ctx context.Context, env events.Envelope) error {
	t, ok, err := ExtractHealth(env)
	if err != nil {
		return fmt.Errorf("%w: %w: %s", events.ErrPermanent, ErrBadHealth, env.Type)
	}
	if !ok {
		if env.Type == "issue_sla.breached" || env.Type == "csat_response.submitted" {
			return nil // an event without a customer has no health to recompute
		}
		return nil
	}
	if c.Health == nil || env.ID == uuid.Nil || env.WorkspaceID == uuid.Nil {
		return ErrBadHealth
	}
	return c.Health.Enqueue(ctx, env.WorkspaceID, t.Customer, env.ID.String())
}
