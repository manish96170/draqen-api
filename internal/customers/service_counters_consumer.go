package customers

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Consumer name and queue. The queue is a PLACEHOLDER of this unit: the catalogue routes none of these events to a customers queue (lane A: event routing
// coverage for the counters consumer, see the report); the consumer is not registered.
const (
	CountersConsumerName  = "customers.counters"
	CountersConsumerQueue = "events-config"
)

// CountersConsumer is the module side of F14 5.2: per consumed event ONE refresh job per affected customer (old and new), keyed by the event id. It stages no
// event and writes no change row; last_activity_at is bumped through a monotonic UPDATE in the consumer's transaction (db.TxInfoFrom).
type CountersConsumer struct {
	Refresh RefreshEnqueuer
	Health  HealthRecomputeEnqueuer
	Issues  IssueCustomers
}

var _ events.Consumer = (*CountersConsumer)(nil)

func (*CountersConsumer) Name() string  { return CountersConsumerName }
func (*CountersConsumer) Queue() string { return CountersConsumerQueue }

// Handle ignores other event types. An unreadable payload is permanent; a port error is returned so the dispatcher retries the delivery (the dedupe key
// makes the retry safe).
func (c *CountersConsumer) Handle(ctx context.Context, env events.Envelope) error {
	t, ok, err := Extract(env)
	if err != nil {
		return fmt.Errorf("%w: %w: %s", events.ErrPermanent, ErrBadCounters, env.Type)
	}
	if !ok {
		return nil
	}
	if c.Refresh == nil || env.ID == uuid.Nil || env.WorkspaceID == uuid.Nil {
		return ErrBadCounters
	}
	ids := t.Customers
	if len(t.Issues) > 0 {
		if c.Issues == nil {
			return ErrBadCounters
		}
		found, err := c.Issues.CustomersOfIssues(ctx, env.WorkspaceID, t.Issues)
		if err != nil {
			return err
		}
		ids = append([]uuid.UUID(nil), ids...)
		for _, id := range found {
			ids = add(ids, &id)
		}
	}
	if t.Health && c.Health == nil || t.Activity != nil && len(ids) > 0 && !hasTx(ctx) {
		return ErrBadCounters // fail closed: never claim the event without the health recompute or the activity bump it requires
	}
	trigger := env.ID.String()
	for _, id := range ids {
		if t.Activity != nil {
			ti, _ := db.TxInfoFrom(ctx)
			if _, err = BumpLastActivity(ctx, ti.Q, env.WorkspaceID, id, *t.Activity); err != nil {
				return err
			}
		}
		if t.Refresh {
			if err = c.Refresh.Enqueue(ctx, env.WorkspaceID, id, trigger); err != nil {
				return err
			}
		}
		if t.Health {
			if err = c.Health.Enqueue(ctx, env.WorkspaceID, id, trigger); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasTx(ctx context.Context) bool {
	ti, ok := db.TxInfoFrom(ctx)
	return ok && ti.Q != nil
}
