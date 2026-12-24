package customers

import (
	"encoding/json"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evTierCreated    = "customer_tier.created"
	evTierUpdated    = "customer_tier.updated"
	evTierArchived   = "customer_tier.archived"
	evHealthConfig   = "customer_health_config.updated"
	evFXRatesUpdated = "customer_fx_rates.updated"
	evDemand         = "customer_demand.recomputed"

	// TierEntityType and HealthConfigEntityType are the change_log and outbox entity types of the workspace-wide configuration rows.
	TierEntityType         = "customer_tier"
	HealthConfigEntityType = "customer_health_config"
)

// TierSnap is the `tier` of the catalogue.
type TierSnap struct {
	ID            uuid.UUID  `json:"id"`
	Key           string     `json:"key"`
	Name          string     `json:"name"`
	Color         *string    `json:"color"`
	SLAPolicyID   *uuid.UUID `json:"sla_policy_id"`
	SLACalendarID *uuid.UUID `json:"sla_calendar_id"`
	IsDefault     bool       `json:"is_default"`
}

// configEvent is a workspace-ordered configuration event with a `log` audit row (F14 6.4) and IK V.
func configEvent(typ, entityType, action string, id uuid.UUID, version int, payload map[string]any) events.Event {
	v := version
	e := internalEvent(typ, events.EntityRef{Type: entityType, ID: id, Version: &v}, uuid.Nil, events.IKVersion(id, version), payload)
	return withChange(withAudit(e, "log", catConf, nil), entityType, action)
}

func EventTierCreated(t TierSnap, version int) events.Event {
	return configEvent(evTierCreated, TierEntityType, "create", t.ID, version, map[string]any{"tier": t})
}

// EventTierUpdated: from names the changed fields (updated_from carries names only).
func EventTierUpdated(t TierSnap, version int, changed []string) events.Event {
	e := configEvent(evTierUpdated, TierEntityType, "update", t.ID, version, map[string]any{"tier": t})
	e.UpdatedFrom = map[string]any{"changed": nonNilStrings(changed)}
	return e
}

func EventTierArchived(tier uuid.UUID, version, movedCustomers int) events.Event {
	return configEvent(evTierArchived, TierEntityType, "update", tier, version, map[string]any{"tier_id": tier, "moved_customer_count": movedCustomers})
}

// HealthConfigSnap is the `config` of the catalogue.
type HealthConfigSnap struct {
	IsEnabled     bool            `json:"is_enabled"`
	WindowDays    int             `json:"window_days"`
	Weights       json.RawMessage `json:"weights"`
	Bands         json.RawMessage `json:"bands"`
	RecomputeCron string          `json:"recompute_cron"`
}

func EventHealthConfigUpdated(id uuid.UUID, version int, cfg HealthConfigSnap, changed []string) events.Event {
	e := configEvent(evHealthConfig, HealthConfigEntityType, "update", id, version, map[string]any{"config": cfg})
	e.UpdatedFrom = map[string]any{"changed": nonNilStrings(changed)}
	return e
}

// EventFXRatesUpdated is customer_fx_rates.updated (IK `fx:{workspace_id}:{settings_version}`: the monotonic version of the settings write, because the content hash fx_version repeats on A, B, A). The rate values are never in the payload. updated_from carries the PREVIOUS base and fx_version.
func EventFXRatesUpdated(ws uuid.UUID, settingsVersion int, base, asOf string, currencyCount int, fxVersion string, missingForCustomers int, previousBase, previousFXVersion string) events.Event {
	e := internalEvent(evFXRatesUpdated, events.EntityRef{Type: "workspace", ID: ws}, uuid.Nil, "fx:"+ws.String()+":"+strconv.Itoa(settingsVersion), map[string]any{
		"base": base, "as_of": asOf, "currency_count": currencyCount, "fx_version": fxVersion, "missing_for_customers": missingForCustomers})
	e.UpdatedFrom = map[string]any{"base": previousBase, "fx_version": previousFXVersion}
	return withAudit(e, "log", catConf, nil)
}

// EventDemandRecomputed is customer_demand.recomputed (IK `demand:{job_id}`). It has no audit row: the catalogue marks it AN only (no AU), and `AL` in its Keys
// column is the store legend (events.md 1.x: AL = audit_log retention), shared by 57 events that are not AU; only AU writes an audit row. A system job has no actor. trigger is nightly, fx_change, arr_change, merge or manual.
func EventDemandRecomputed(job uuid.UUID, issuesChanged, customersConsidered int, trigger, fxVersion string, page ...string) events.Event {
	ik := "demand:" + job.String()
	if len(page) > 0 {
		ik += ":" + page[0] // a reconcile stages one event per WRITING page (crash safe), keyed by the page's first issue id
	}
	return internalEvent(evDemand, events.EntityRef{Type: "job", ID: job}, uuid.Nil, ik, map[string]any{
		"issues_changed": issuesChanged, "customers_considered": customersConsidered, "trigger": trigger, "fx_version": fxVersion})
}
