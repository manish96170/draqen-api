package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evDomainAdded    = "customer_domain.added"
	evDomainRemoved  = "customer_domain.removed"
	evDomainVerified = "customer_domain.verified"

	// DomainEntityType is the outbox entity type of a customer domain.
	DomainEntityType = "customer_domain"
)

// DomainSnap is the `domain` of customer_domain.added.
type DomainSnap struct {
	ID                      uuid.UUID `json:"id"`
	CustomerID              uuid.UUID `json:"customer_id"`
	Domain                  string    `json:"domain"`
	CreateContactsFromEmail bool      `json:"create_contacts_from_email"`
}

func domainEvent(typ string, customer, id, write uuid.UUID, payload map[string]any) events.Event {
	e := internalEvent(typ, events.EntityRef{Type: DomainEntityType, ID: id}, customer, id.String()+":"+write.String(), payload)
	return withAudit(e, "security", "security", nil)
}

// EventDomainAdded, EventDomainRemoved and EventDomainVerified carry a `security` audit row (F14 6.4). write is a fresh id of this write: a domain has no
// version column, and a verification repeats for one domain.
func EventDomainAdded(d DomainSnap, write uuid.UUID) events.Event {
	return domainEvent(evDomainAdded, d.CustomerID, d.ID, write, map[string]any{"domain": d})
}

func EventDomainRemoved(d DomainSnap, write uuid.UUID) events.Event {
	return domainEvent(evDomainRemoved, d.CustomerID, d.ID, write, map[string]any{"domain_id": d.ID, "customer_id": d.CustomerID, "domain": d.Domain})
}

// EventDomainVerified: method is dns or attestation; verifiedBy is the staff member of an attestation, nil for dns.
func EventDomainVerified(d DomainSnap, method string, verifiedBy *uuid.UUID, write uuid.UUID) events.Event {
	return domainEvent(evDomainVerified, d.CustomerID, d.ID, write, map[string]any{"domain_id": d.ID, "customer_id": d.CustomerID, "domain": d.Domain,
		"method": method, "verified_by": verifiedBy})
}
