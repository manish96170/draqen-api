package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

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

type pending struct {
	typ  string
	c    Customer
	body map[string]any
	from map[string]any
	act  string
}

// emitAll stages the events of one write. They are internal (staff) events: Audience{Internal: true}, never a list of customer ids. The rollup
// customer.updated carries the names of the changed fields, never values.
func emitAll(ctx context.Context, tx db.Tx, evs []pending) error {
	for _, p := range evs {
		v := p.c.Version
		ent := events.EntityRef{Type: EntityType, ID: p.c.ID, Key: p.c.Slug, Version: &v}
		p.body["v"] = 1
		err := events.From(tx).Emit(ctx, events.Event{Type: p.typ, Entity: ent, Payload: p.body, UpdatedFrom: p.from, Visibility: "internal",
			Audience:       events.Audience{Internal: true},
			Scope:          events.Scope{CustomerID: p.c.ID},
			IdempotencyKey: events.IKVersion(p.c.ID, p.c.Version),
			Audit:          auditOf(p.typ, ent, p.body),
			Change:         &events.ChangeSpec{EntityType: EntityType, Action: p.act, Channels: []string{"ws"}}})
		if err != nil {
			return err
		}
	}
	return nil
}

// auditOf is the `log` audit row of F14 6.4 and x-audit of createCustomer and updateCustomer: create, edit (the rollup) and a contract change each write
// one, in the transaction of the write. audit.write admits only an id or enum as metadata: a contract change names its changed fields in `reason` (colon-joined) and never a value.
func auditOf(typ string, ent events.EntityRef, body map[string]any) *events.AuditRow {
	if typ != evCreated && typ != evUpdated && typ != evContractUpdated {
		return nil
	}
	d := map[string]any{"category": "data"}
	if f, ok := body["audit_reason"].(string); ok {
		d["reason"] = f
	}
	return &events.AuditRow{Outcome: "success", Level: "log", Target: ent, Details: d}
}
