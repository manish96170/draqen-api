package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Touch is what an event means for the counters: the customers to refresh, issues whose customer a port must look up, and a last_activity_at bump.
type Touch struct {
	Customers []uuid.UUID // refresh these (nulls and duplicates removed, order of first appearance)
	Issues    []uuid.UUID // customer unknown from the envelope: resolve through IssueCustomers
	Activity  *time.Time  // bump last_activity_at of Customers to this (the creation time of the issue or comment, never the delivery time)
	Refresh   bool        // enqueue the counters refresh (false for a comment: it only bumps activity)
	Health    bool        // also enqueue the delayed health recompute
}

func add(out []uuid.UUID, ids ...*uuid.UUID) []uuid.UUID {
	for _, p := range ids {
		if p == nil || *p == uuid.Nil {
			continue
		}
		dup := false
		for _, x := range out {
			dup = dup || x == *p
		}
		if !dup {
			out = append(out, *p)
		}
	}
	return out
}

func scoped(env events.Envelope) []uuid.UUID { return add(nil, &env.Meta.Scope.CustomerID) }

// issueSnap is the part of IssueSnap and CommentSnap the consumer reads.
type snapBody struct {
	Issue struct {
		ID         uuid.UUID  `json:"id"`
		CustomerID *uuid.UUID `json:"customer_id"`
		CreatedAt  time.Time  `json:"created_at"`
	} `json:"issue"`
	Comment struct {
		TargetType string    `json:"target_type"`
		TargetID   uuid.UUID `json:"target_id"`
		IssueID    uuid.UUID `json:"issue_id"`
		Visibility string    `json:"visibility"`
		CreatedAt  time.Time `json:"created_at"`
	} `json:"comment"`
	From   *uuid.UUID `json:"from_customer_id"`
	To     *uuid.UUID `json:"to_customer_id"`
	Source uuid.UUID  `json:"source_issue_id"`
	Target uuid.UUID  `json:"target_issue_id"`
}

// Extract is pure: it reads only the envelope. ok is false for an event type the consumer does not handle or a payload it cannot read (err).
func Extract(env events.Envelope) (t Touch, ok bool, err error) {
	var b snapBody
	switch env.Type {
	case "issue.created", "issue.deleted", "issue.restored", "issue.status_changed", "issue.customer_changed", "issue.merged", "issue.moved",
		"issue_sla.breached", "issue_sla.met", "issue_sla.stopped", "issue_sla.set", "comment.created":
		if len(env.Payload) > 0 {
			if err = json.Unmarshal(env.Payload, &b); err != nil {
				return Touch{}, false, err
			}
		}
	default:
		return Touch{}, false, nil
	}
	switch env.Type {
	case "issue.created":
		t.Customers = add(scoped(env), b.Issue.CustomerID)
		if b.Issue.CustomerID != nil && !b.Issue.CreatedAt.IsZero() {
			at := b.Issue.CreatedAt
			t.Activity = &at
		}
	case "issue.customer_changed":
		t.Customers = add(scoped(env), b.From, b.To)
	case "issue.merged":
		t.Issues = []uuid.UUID{b.Source, b.Target}
	case "comment.created":
		if b.Comment.TargetType != "issue" || b.Comment.Visibility != "external" || b.Comment.CreatedAt.IsZero() {
			return Touch{}, false, nil
		}
		at := b.Comment.CreatedAt
		t.Activity = &at
		t.Customers, t.Issues = scoped(env), nil
		if len(t.Customers) == 0 {
			// issue_id is optional in CommentSnap; target_id (an issue here) is required
			t.Issues = add(nil, &b.Comment.IssueID)
			if len(t.Issues) == 0 {
				t.Issues = add(nil, &b.Comment.TargetID)
			}
		}
	default:
		t.Customers = scoped(env)
		if len(t.Customers) == 0 {
			t.Issues = add(nil, issueOf(env))
		}
		t.Health = env.Type == "issue_sla.breached"
	}
	t.Refresh = env.Type != "comment.created"
	return t, true, nil
}

// issueOf is the issue an envelope is about: the entity when it is an issue, else the scope.
func issueOf(env events.Envelope) *uuid.UUID {
	if env.Entity.Type == "issue" {
		return &env.Entity.ID
	}
	return &env.Meta.Scope.IssueID
}
