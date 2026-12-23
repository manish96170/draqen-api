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

// EventContactRemoved builds customer.contact_removed. A move is a removal on the old customer plus an addition on the new one.
func EventContactRemoved(level string, contact, customer, write uuid.UUID) events.Event {
	ent := events.EntityRef{Type: ContactEntityType, ID: contact}
	e := internalEvent(evContactRemoved, ent, customer, contact.String()+":"+write.String(), map[string]any{"contact_id": contact, "customer_id": customer})
	return withChange(withAudit(e, level, catData, nil), ContactEntityType, "remove")
}
