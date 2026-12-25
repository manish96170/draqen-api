package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// LifeInput names the customer of an archive or restore (uuid or slug).
type LifeInput struct{ Ref string }

// DeleteInput is deleteCustomer: ConfirmName must equal the customer name (RULE-5).
type DeleteInput struct{ Ref, ConfirmName string }

// GroupQuery is groupCustomers: GroupBy is tier, owner, status or health_band. The filter is the compiled part of the list filter (the handler compiles
// the AST); archived customers are counted only when IncludeArchived is set, as in the list (RULE-4), merged-away ones never (RULE-8).
type GroupQuery struct {
	GroupBy         string
	Filter          Filter
	IncludeArchived bool
}

// Group is one item of the contract groups: key null for "none" (no tier, no owner, no band), label omitted then.
type Group struct {
	Key   *string `json:"key"`
	Label string  `json:"label,omitempty"`
	Count int     `json:"count"`
}

// GroupList is the body of groupCustomers.
type GroupList struct {
	Groups []Group `json:"groups"`
}

// Summary is the contract CustomerSummary: every key is always present; the nullable ones are null. It carries no financial value.
type Summary struct {
	OpenIssueCount         int          `json:"open_issue_count"`
	BreachedOpenCount      int          `json:"breached_open_count"`
	AtRiskOpenCount        int          `json:"at_risk_open_count"`
	WaitingOnCustomerCount int          `json:"waiting_on_customer_count"`
	Closed30d              int          `json:"closed_30d"`
	Opened30d              int          `json:"opened_30d"`
	OpenRequests           *int         `json:"open_requests,omitempty"`
	LinkedIssueCount       *int         `json:"linked_issue_count,omitempty"`
	LastActivityAt         *time.Time   `json:"last_activity_at"`
	HealthBand             *string      `json:"health_band"`
	CSATAvg90d             *json.Number `json:"csat_avg_90d"`
}

// ActivityQuery is listCustomerActivity.
type ActivityQuery struct {
	Ref   string
	First int
	After string
}

// ActivityRow is the stored customer_events row.
type ActivityRow struct {
	ID        uuid.UUID
	EventType string
	ActorType string
	ActorID   *uuid.UUID
	Payload   json.RawMessage
	CreatedAt time.Time
}

// ActivityActor is the contract actor object of an activity node.
type ActivityActor struct {
	Type string     `json:"type"`
	ID   *uuid.UUID `json:"id"`
}

// ActivityNode is one item of the activity feed: id, type, actor, data (the event payload as stored) and created_at.
type ActivityNode struct {
	ID        uuid.UUID       `json:"id"`
	Type      string          `json:"type"`
	Actor     ActivityActor   `json:"actor"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
}

// ActivityPage is the contract ActivityPage.
type ActivityPage struct {
	Nodes    []ActivityNode `json:"nodes"`
	PageInfo PageInfo       `json:"page_info"`
}

func activityNode(r ActivityRow, mayRequests bool, link ...linkView) ActivityNode {
	data := projectPayload(r.EventType, r.Payload, mayRequests, link...)
	return ActivityNode{ID: r.ID, Type: r.EventType, Actor: ActivityActor{Type: r.ActorType, ID: r.ActorID}, Data: data, CreatedAt: r.CreatedAt}
}

// ActivityPos is the keyset position of an event: its time and id.
type ActivityPos struct {
	ID uuid.UUID
	At time.Time
}
