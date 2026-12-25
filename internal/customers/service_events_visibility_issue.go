package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Causes of issue.visibility_changed that F14 emits (catalogue enum: toggle, hide_label, customer_filter, customer_changed, type_default; the other two
// belong to the issue and type modules).
const (
	CauseHideLabel       = "hide_label"
	CauseCustomerFilter  = "customer_filter"
	CauseCustomerChanged = "customer_changed"
)

const evIssueVisibility = "issue.visibility_changed"

// IssueVisibility is the input of issue.visibility_changed for one customer's gain or loss of one issue. Version is the customer version of the save that
// queued the recompute, Attempt the attempt of the job run: together they make the idempotency key. The outbox refuses a repeated key and the failure would
// roll back the whole page, so a retried run (after a crash between pages) takes a fresh key per attempt; a gain or a loss is idempotent for its consumers.
type IssueVisibility struct {
	IssueID, CustomerID uuid.UUID
	Visible, Previous   bool
	Cause               string
	Version, Attempt    int
}

// The key holds the job attempt on purpose: the outbox refuses a repeated key and would roll the whole page back, so a retry after a crash between pages
// emits the already announced issues of an earlier attempt AGAIN under a fresh key. Consumers see a repeated gain or loss with the same values (idempotent
// by content: a webhook delivery of Issue/create twice, a sync row set twice); they do not dedupe by this key across attempts. Accepted, bounded by the 5 attempts.
// EventIssueVisibilityChanged is issue.visibility_changed as the F14 recompute job emits it (events.md R14: origin system, notifications and rules
// suppressed). The audience is the customer; the customer id lists (owner B94) are internal fields, stripped from the customer view. The payload holds no
// issue content.
func EventIssueVisibilityChanged(v IssueVisibility) events.Event {
	before, after := []uuid.UUID{}, []uuid.UUID{}
	if v.Previous {
		before = append(before, v.CustomerID)
	}
	if v.Visible {
		after = append(after, v.CustomerID)
	}
	p := map[string]any{"v": 1, "is_visible_to_customer": v.Visible, "previous": v.Previous, "cause": v.Cause, "customer_ids_before": before, "customer_ids_after": after}
	return events.Event{Type: evIssueVisibility, Entity: events.EntityRef{Type: "issue", ID: v.IssueID}, Scope: events.Scope{IssueID: v.IssueID, CustomerID: v.CustomerID},
		Payload: p, UpdatedFrom: map[string]any{"is_visible_to_customer": v.Previous}, Visibility: "customer",
		Audience: events.Audience{Internal: true, Customers: []uuid.UUID{v.CustomerID}}, InternalFields: []string{"customer_ids_before", "customer_ids_after"},
		Suppress: []string{"notifications", "rules"}, IdempotencyKey: v.IssueID.String() + ":customer:" + itoa(v.Version) + ":" + itoa(v.Attempt),
		Change: &events.ChangeSpec{EntityType: "issue", Action: "update", Channels: []string{"issue:" + v.IssueID.String()}}}
}
