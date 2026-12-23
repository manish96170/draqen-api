package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// constructorCases lists one call of every constructor.
func constructorCases() []events.Event {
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
	return []events.Event{
		EventCustomerCreated(c, "api"),
		EventCustomerUpdated(c, nil),
		EventTierChanged(old, c),
		EventOwnerChanged(old, c),
		EventSLABindingChanged(old, c),
		EventContractUpdated(c, []string{"arr_cents"}),
		EventCustomerDeleted(c),
		EventHealthChanged(c, 40, 80, "watch", []byte(`{}`), 90, &fx, nil),
		EventVisibilityChanged(VisibilityChange{Scope: "customer", WorkspaceID: other, CustomerID: &id, Mode: &mode, AssigneeDisplay: &disp}),
		EventContact(evContactAdded, "create", "log", contact, "manual", "active", write),
		EventContact(evContactUpdated, "update", "log", contact, "manual", "active", write),
		EventContactRemoved("log", other, id, write),
		EventNote(evNoteAdded, "create", NoteRow{ID: other, CustomerID: id}, write, nil),
		EventNote(evNoteUpdated, "update", NoteRow{ID: other, CustomerID: id}, write, nil),
		EventNote(evNoteDeleted, "remove", NoteRow{ID: other, CustomerID: id}, write, nil),
		EventProjectLink(evProjectLinked, "create", c, other),
		EventProjectLink(evProjectUnlink, "update", c, other),
		EventRequestWritten(evRequestCreated, req, write),
		EventRequestWritten(evRequestUpdated, req, write),
		EventRequestLinked(id, other, write, nil, 2, write),
		EventRequestUnlinked(id, other, write, 1, write),
		EventRequestDeleted(id, other, write),
		EventDomainAdded(dom, write),
		EventDomainRemoved(dom, write),
		EventDomainVerified(dom, "dns", nil, write),
		EventTierCreated(tier, 1),
		EventTierUpdated(tier, 2, nil),
		EventTierArchived(other, 3, 0),
		EventHealthConfigUpdated(other, 2, HealthConfigSnap{Weights: json.RawMessage(`{}`), Bands: json.RawMessage(`{}`)}, nil),
		EventMerged(m, MergeMoved{}, MergeSkipped{}, nil, now),
		EventMergeReverted(m, MergeRestored{}, 0),
		EventMergeFinalized(m, now),
		EventFXRatesUpdated(id, "USD", "2026-11-01", 3, "fx1", 0, "fx0"),
		EventDemandRecomputed(write, 1, 1, "nightly", "fx1"),
	}
}

// f14Events is every event of F14 5.1 that has a catalogue entry: each needs a constructor case.
var f14Events = []string{"customer.created", "customer.updated", "customer.tier_changed", "customer.owner_changed", "customer.contract_updated",
	"customer.sla_binding_changed", "customer.visibility_changed", "customer.deleted", "customer.contact_added", "customer.contact_updated", "customer.contact_removed",
	"customer.note_added", "customer.note_updated", "customer.note_deleted", "customer.project_linked", "customer.project_unlinked", "customer_domain.added",
	"customer_domain.removed", "customer_domain.verified", "customer_request.created", "customer_request.updated", "customer_request.deleted",
	"customer_request.linked", "customer_request.unlinked", "customer_tier.created", "customer_tier.updated", "customer_tier.archived",
	"customer_health_config.updated", "customer.health_changed", "customer.merged", "customer.merge_reverted", "customer.merge_finalized",
	"customer_fx_rates.updated", "customer_demand.recomputed"}
