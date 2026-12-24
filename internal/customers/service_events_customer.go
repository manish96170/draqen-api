package customers

import (
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evDeleted        = "customer.deleted"
	evVisibility     = "customer.visibility_changed"
	evHealthChanged  = "customer.health_changed"
	catData, catConf = "data", "config"
)

func internalEvent(typ string, ent events.EntityRef, customer uuid.UUID, ik string, payload map[string]any) events.Event {
	payload["v"] = 1
	return events.Event{Type: typ, Entity: ent, Scope: events.Scope{CustomerID: customer}, Payload: payload, Visibility: "internal",
		Audience: events.Audience{Internal: true}, IdempotencyKey: ik}
}

// withAudit adds the audit row of F14 6.4: level log or security, ids and enums only (audit.write refuses a value).
func withAudit(e events.Event, level, category string, details map[string]any) events.Event {
	d := map[string]any{"category": category}
	for k, v := range details {
		d[k] = v
	}
	e.Audit = &events.AuditRow{Outcome: "success", Level: level, Target: e.Entity, Details: d}
	return e
}

func withChange(e events.Event, entityType, action string) events.Event {
	e.Change = &events.ChangeSpec{EntityType: entityType, Action: action, Channels: []string{"ws"}}
	return e
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func custEnt(c Customer) events.EntityRef {
	v := c.Version
	return events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Slug, Version: &v}
}

func customerEvent(typ string, c Customer, action string, payload map[string]any) events.Event {
	e := internalEvent(typ, custEnt(c), c.ID, events.IKVersion(c.ID, c.Version), payload)
	return withChange(e, EntityType, action)
}

// EventCustomerCreated is customer.created. source is ui, api, import, crm, auto_join or batch_upsert. snap carries no financial value.
func EventCustomerCreated(c Customer, source string) events.Event {
	return withAudit(customerEvent(evCreated, c, "create", map[string]any{"customer": snap(c), "source": source}), "log", catData, nil)
}

// EventCustomerUpdated is the rollup customer.updated: the names of the changed fields, never values.
func EventCustomerUpdated(c Customer, changed []string) events.Event {
	changed = nonNilStrings(changed)
	e := customerEvent(evUpdated, c, "update", map[string]any{"customer": snap(c), "changed": changed})
	e.UpdatedFrom = map[string]any{"changed": changed}
	return withAudit(e, "log", catData, nil)
}

func EventTierChanged(old, c Customer) events.Event {
	return customerEvent(evTierChanged, c, "update", map[string]any{"from_tier_id": old.TierID, "to_tier_id": c.TierID})
}

func EventOwnerChanged(old, c Customer) events.Event {
	return customerEvent(evOwnerChanged, c, "update", map[string]any{"from_user_id": old.OwnerID, "to_user_id": c.OwnerID})
}

func EventSLABindingChanged(old, c Customer) events.Event {
	return customerEvent(evSLAChanged, c, "update", map[string]any{"sla_policy_id": c.SLAPolicyID, "calendar_id": c.SLACalendarID,
		"previous": map[string]any{"sla_policy_id": old.SLAPolicyID, "calendar_id": old.SLACalendarID}})
}

// EventContractUpdated is customer.contract_updated: the fact of a change only. The audit row names the changed fields (colon-joined), never a value.
func EventContractUpdated(c Customer, fields []string) events.Event {
	e := customerEvent(evContractUpdated, c, "update", map[string]any{"contract_changed": true})
	return withAudit(e, "log", catData, map[string]any{"reason": strings.Join(fields, ":")})
}

// EventCustomerDeleted is customer.deleted, a security-level audit (F14 6.4).
func EventCustomerDeleted(c Customer) events.Event {
	return withAudit(customerEvent(evDeleted, c, "remove", map[string]any{"customer_id": c.ID}), "security", "security", nil)
}

// EventHealthChanged is customer.health_changed when a recompute moves an ESTABLISHED band. The catalogue marks it NT and AN only (no RT, no AU), so it stages
// no change row and no audit row. revision is customers.health_revision after the crossing: the idempotency key is customer:revision because the recompute does not bump
// customers.version, so a repeated crossing (good, watch, good) must not repeat a key. signals is the stored JSON of the signals; missing names the signals dropped.
func EventHealthChanged(c Customer, revision int64, score, previous int, band string, signals []byte, windowDays int, fxVersion *string, missing []string) events.Event {
	return internalEvent(evHealthChanged, custEnt(c), c.ID, healthChangedKey(c.ID, revision), map[string]any{"score": score, "previous": previous, "band": band,
		"signals": rawOrNull(signals), "window_days": windowDays, "fx_version": fxVersion, "missing": nonNilStrings(missing)})
}

func healthChangedKey(id uuid.UUID, revision int64) string {
	return id.String() + ":" + strconv.FormatInt(revision, 10)
}

var contractFields = []string{"contract_plan", "contract_start", "contract_end", "arr_cents", "currency"}

// updateEvents are the events of one patch: the rollup customer.updated (one per transaction), plus the specific ones (F14 5.1).
func updateEvents(old, c Customer, changed []string) []events.Event {
	evs := []events.Event{EventCustomerUpdated(c, changed)}
	if slices.Contains(changed, "tier_id") {
		evs = append(evs, EventTierChanged(old, c))
	}
	if slices.Contains(changed, "owner_id") {
		evs = append(evs, EventOwnerChanged(old, c))
	}
	if slices.Contains(changed, "sla_policy_id") || slices.Contains(changed, "sla_calendar_id") {
		evs = append(evs, EventSLABindingChanged(old, c))
	}
	if f := slices.DeleteFunc(slices.Clone(changed), func(n string) bool { return !slices.Contains(contractFields, n) }); len(f) > 0 {
		evs = append(evs, EventContractUpdated(c, f))
	}
	return evs
}
