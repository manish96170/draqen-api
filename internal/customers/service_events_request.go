package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evRequestCreated  = "customer_request.created"
	evRequestUpdated  = "customer_request.updated"
	evRequestDeleted  = "customer_request.deleted"
	evRequestLinked   = "customer_request.linked"
	evRequestUnlinked = "customer_request.unlinked"

	// RequestEntityType is the change_log and outbox entity type of a request.
	RequestEntityType = "customer_request"
)

// RequestSnap is the `request` of the catalogue. Source is email, call, slack, api, manual or portal.
type RequestSnap struct {
	ID         uuid.UUID  `json:"id"`
	CustomerID uuid.UUID  `json:"customer_id"`
	ContactID  *uuid.UUID `json:"contact_id"`
	IssueID    *uuid.UUID `json:"issue_id"`
	Body       struct {
		Text string `json:"text"`
	} `json:"body"`
	Source    string    `json:"source"`
	CreatedBy uuid.UUID `json:"created_by"`
}

func requestEvent(typ, action string, customer, id, write uuid.UUID, payload map[string]any, extra ...uuid.UUID) events.Event {
	ik := id.String() + ":" + write.String()
	for _, x := range extra {
		ik += ":" + x.String() // a link event is keyed per issue: one write can link many
	}
	e := internalEvent(typ, events.EntityRef{Type: RequestEntityType, ID: id}, customer, ik, payload)
	return withChange(e, RequestEntityType, action)
}

// EventRequestWritten builds customer_request.created or customer_request.updated. write is a fresh id of this write (a request has no version column).
func EventRequestWritten(typ string, r RequestSnap, write uuid.UUID) events.Event {
	action := "update"
	if typ == evRequestCreated {
		action = "create"
	}
	return withAudit(requestEvent(typ, action, r.CustomerID, r.ID, write, map[string]any{"request": r}), "log", catData, nil)
}

// EventRequestLinked builds customer_request.linked. demand_revenue is always null: no financial value leaves in an event (F14 6.4, 11.4); a consumer reads it
// through the permissioned API.
func EventRequestLinked(customer, request, issue uuid.UUID, previous *uuid.UUID, demandCount int, write uuid.UUID) events.Event {
	return requestEvent(evRequestLinked, "update", customer, request, write, map[string]any{"request_id": request, "issue_id": issue, "previous_issue_id": previous,
		"demand_count": demandCount, "demand_revenue": nil}, issue)
}

func EventRequestUnlinked(customer, request, issue uuid.UUID, demandCount int, write uuid.UUID) events.Event {
	return requestEvent(evRequestUnlinked, "update", customer, request, write, map[string]any{"request_id": request, "issue_id": issue, "demand_count": demandCount}, issue)
}

func EventRequestDeleted(customer, request, write uuid.UUID) events.Event {
	return requestEvent(evRequestDeleted, "remove", customer, request, write, map[string]any{"request_id": request})
}
