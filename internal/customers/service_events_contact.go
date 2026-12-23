package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evContactAdded   = "customer.contact_added"
	evContactUpdated = "customer.contact_updated"
	evContactRemoved = "customer.contact_removed"

	// ContactEntityType is the change_log and outbox entity type of a contact.
	ContactEntityType = "customer_contact"
)

// ContactSnap is the `contact` of the catalogue. Source is manual, invite, email, import, auto_join, crm or customer_admin; Status active, invited or disabled.
type ContactSnap struct {
	ID         uuid.UUID  `json:"id"`
	CustomerID uuid.UUID  `json:"customer_id"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	UserID     *uuid.UUID `json:"user_id"`
}

// EventContact builds customer.contact_added or customer.contact_updated. level is log, or security for a contact move, a customer-admin invite or a role change
// (F14 6.4). write is a fresh id of this write: a contact has no version column, so the key (id:write) is unique per write.
func EventContact(typ, action, level string, c ContactSnap, source, status string, write uuid.UUID) events.Event {
	ent := events.EntityRef{Type: ContactEntityType, ID: c.ID}
	e := internalEvent(typ, ent, c.CustomerID, c.ID.String()+":"+write.String(), map[string]any{"contact": c, "source": source, "status": status})
	return withChange(withAudit(e, level, catData, nil), ContactEntityType, action)
}

// EventContactRemoved builds customer.contact_removed for a contact that is deleted (`remove`). A move uses EventContactMovedOut and EventContactMovedIn.
func EventContactRemoved(level string, contact, customer, write uuid.UUID) events.Event {
	ent := events.EntityRef{Type: ContactEntityType, ID: contact}
	e := internalEvent(evContactRemoved, ent, customer, contact.String()+":"+write.String(), map[string]any{"contact_id": contact, "customer_id": customer})
	return withChange(withAudit(e, level, catData, nil), ContactEntityType, "remove")
}

// EventContactMovedOut is the removed side of a contact move (F14 5.1: removed old + added new in one tx; security audit, F14 6.4). The contact survives on
// the other customer, so it stages an `update` of the contact entity, not a `remove`: the change rows of one tx coalesce per entity and the last action wins.
func EventContactMovedOut(contact, customer, write uuid.UUID) events.Event {
	e := EventContactRemoved("security", contact, customer, write)
	e.Change.Action = "update"
	return e
}

// EventContactMovedIn is the added side of a contact move: an `update` of the existing contact entity (a `create` would be wrong and would also win the coalescing).
func EventContactMovedIn(c ContactSnap, source, status string, write uuid.UUID) events.Event {
	return EventContact(evContactAdded, "update", "security", c, source, status, write)
}
