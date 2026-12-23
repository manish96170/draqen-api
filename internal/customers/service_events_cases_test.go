package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

type evCase struct {
	ev    events.Event
	added []string
}

// constructorCases lists one call of every constructor. added: keys the F14 addendum or a documented U-04/U-08 payload adds to the catalogue row
// (addenda/F14-events.md B, E; note events keep customer_id and mentions).
func constructorCases() []evCase {
	id, other, write := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()
	c := Customer{ID: id, Slug: "acme", Name: "Acme", Version: 3, TierID: &other, OwnerID: &other}
	old := Customer{ID: id, Version: 2}
	m := MergeRef{MergeID: write, SourceID: other, TargetID: id}
	contact := ContactSnap{ID: other, CustomerID: id, Email: "a@b.c", Name: "A", Role: "customer_user"}
	req := RequestSnap{ID: other, CustomerID: id}
	dom := DomainSnap{ID: other, CustomerID: id, Domain: "acme.test"}
	fx := "fx1"
	tier := TierSnap{ID: other, Key: "gold", Name: "Gold"}
	mode, disp := "own", "hidden"
	return []evCase{
		{EventCustomerCreated(c, "api"), nil},
		{EventCustomerUpdated(c, nil), nil},
		{EventTierChanged(old, c), nil},
		{EventOwnerChanged(old, c), nil},
		{EventSLABindingChanged(old, c), nil},
		{EventContractUpdated(c, []string{"arr_cents"}), nil},
		{EventCustomerDeleted(c), nil},
		{EventHealthChanged(c, 40, 80, "watch", []byte(`{}`), 90, &fx, nil), []string{"window_days", "fx_version", "missing"}},
		{EventVisibilityChanged(VisibilityChange{Scope: "customer", WorkspaceID: other, CustomerID: &id, Mode: &mode, AssigneeDisplay: &disp}), []string{"team_id", "settings_changed"}},
		{EventContact(evContactAdded, "create", "log", contact, "manual", "active", write), []string{"source", "status"}},
		{EventContact(evContactUpdated, "update", "log", contact, "manual", "active", write), []string{"source", "status"}},
		{EventContactRemoved("log", other, id, write), nil},
		{EventNote(evNoteAdded, "create", NoteRow{ID: other, CustomerID: id}, write, nil), []string{"customer_id", "mention_user_ids"}},
		{EventNote(evNoteUpdated, "update", NoteRow{ID: other, CustomerID: id}, write, nil), []string{"customer_id"}},
		{EventNote(evNoteDeleted, "remove", NoteRow{ID: other, CustomerID: id}, write, nil), []string{"customer_id"}},
		{EventProjectLink(evProjectLinked, "create", c, other), nil},
		{EventProjectLink(evProjectUnlink, "update", c, other), nil},
		{EventRequestWritten(evRequestCreated, req, write), nil},
		{EventRequestWritten(evRequestUpdated, req, write), nil},
		{EventRequestLinked(id, other, write, nil, 2, write), nil},
		{EventRequestUnlinked(id, other, write, 1, write), nil},
		{EventRequestDeleted(id, other, write), nil},
		{EventDomainAdded(dom, write), nil},
		{EventDomainRemoved(dom, write), nil},
		{EventDomainVerified(dom, "dns", nil, write), nil},
		{EventTierCreated(tier, 1), nil},
		{EventTierUpdated(tier, 2, nil), nil},
		{EventTierArchived(other, 3, 0), nil},
		{EventHealthConfigUpdated(other, 2, HealthConfigSnap{Weights: json.RawMessage(`{}`), Bands: json.RawMessage(`{}`)}, nil), nil},
		{EventMerged(m, MergeMoved{}, MergeSkipped{}, nil, now), []string{"merge_id", "field_choices", "skipped", "undo_until"}},
		{EventMergeReverted(m, MergeRestored{}, 0), []string{"merge_id", "restored", "skipped_conflicts"}},
		{EventMergeFinalized(m, now), nil},
		{EventFXRatesUpdated(id, "USD", "2026-11-01", 3, "fx1", 0, "fx0"), nil},
		{EventDemandRecomputed(write, 1, 1, "nightly", "fx1"), nil},
		{EventIssueVisibilityChanged(id, 4, true, false, nil, nil), nil},
	}
}

// f14Events is every event of F14 5.1 that has a catalogue entry: each needs a constructor case.
var f14Events = []string{"customer.created", "customer.updated", "customer.tier_changed", "customer.owner_changed", "customer.contract_updated",
	"customer.sla_binding_changed", "customer.visibility_changed", "customer.deleted", "customer.contact_added", "customer.contact_updated", "customer.contact_removed",
	"customer.note_added", "customer.note_updated", "customer.note_deleted", "customer.project_linked", "customer.project_unlinked", "customer_domain.added",
	"customer_domain.removed", "customer_domain.verified", "customer_request.created", "customer_request.updated", "customer_request.deleted",
	"customer_request.linked", "customer_request.unlinked", "customer_tier.created", "customer_tier.updated", "customer_tier.archived",
	"customer_health_config.updated", "customer.health_changed", "customer.merged", "customer.merge_reverted", "customer.merge_finalized",
	"customer_fx_rates.updated", "customer_demand.recomputed", "issue.visibility_changed"}
