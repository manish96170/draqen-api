package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// F14 jobs are registered by their own units U-10 to U-14 with their handlers; the platform job_kinds seed must first gain customer.counters_reconcile and
// align the queue names (lane A). This unit registers none: jobs.Reg.Register needs a handler and a stub would hide the gap.
//
// issue.visibility_changed: pending the owner's answer on customer id lists and the cause enum (F14 5.1 vs the issue catalogue); no constructor yet.

// Catalogue names (events.md 3.13).
const (
	evCreated         = "customer.created"
	evUpdated         = "customer.updated"
	evTierChanged     = "customer.tier_changed"
	evOwnerChanged    = "customer.owner_changed"
	evContractUpdated = "customer.contract_updated"
	evSLAChanged      = "customer.sla_binding_changed"
)

// EntityType is the change_log and outbox entity type of a customer.
const EntityType = "customer"

// snap is the CustomerSnap of the catalogue: the customer WITHOUT financial values (an event is internal, but a webhook or search consumer may relay
// it, and F14 6.4 / 11.4 say no financial value ever leaves in an event). contract_updated carries only the fact that a contract field changed.
func snap(c Customer) map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "slug": c.Slug, "status": c.Status, "tier_id": c.TierID, "owner_user_id": c.OwnerID,
		"visibility_mode": c.VisibilityMode, "health_score": c.HealthScore, "sla_policy_id": c.SLAPolicyID, "calendar_id": c.SLACalendarID,
		"version": c.Version, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt}
}

// emitAll stages the events of one write, in order (constructors: service_events_*.go).
func emitAll(ctx context.Context, tx db.Tx, evs []events.Event) error {
	for _, ev := range evs {
		if err := events.From(tx).Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

func eventsOf(evs ...events.Event) []events.Event { return evs }
