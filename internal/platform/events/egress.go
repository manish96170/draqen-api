package events

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// ErrEgressDenied: the event may not leave through this consumer (security context missing or not allowed).
var ErrEgressDenied = errors.New("events: egress denied by security context")

// EgressPolicy is what one receiver (a webhook, a notification target) may see: IncludeRestricted is its opt-in (F19 RULE-13) and CanSee tells
// whether the enabler still sees a given level; a nil CanSee sees none.
type EgressPolicy struct {
	IncludeRestricted bool
	CanSee            func(level uuid.UUID) bool
}

// EgressConsumer is implemented by a consumer that sends event content outside the platform. The dispatcher asks for the policy inside the
// consumer's transaction and calls Handle only when AllowEgress passes; otherwise the event is withheld (claimed, acked, never handed over).
type EgressConsumer interface {
	Consumer
	EgressPolicy(ctx context.Context, env Envelope) (EgressPolicy, error)
}

// IssueRelated reports whether an event body can embed or reference an issue: the entity is an issue, or the scope names one.
func (e Envelope) IssueRelated() bool {
	return e.Entity.Type == "issue" || e.Meta.Scope.IssueID != uuid.Nil
}

// AllowEgress implements the reference-closure rule (R2-S2, I-S1): an issue-related event without ctx is not deliverable (fail closed); any
// referenced security level (including the one of updated_from) needs the receiver's opt-in and a still-visible level.
func (e Envelope) AllowEgress(p EgressPolicy) error {
	c := e.Meta.Ctx
	if !c.Present {
		if e.IssueRelated() {
			return ErrEgressDenied
		}
		return nil
	}
	levels := append([]uuid.UUID(nil), c.RefsSecurityLevelIDs...)
	if c.SecurityLevelID != nil {
		levels = append(levels, *c.SecurityLevelID)
	}
	if len(e.Meta.UpdatedFrom) > 0 {
		var u struct {
			Level *uuid.UUID `json:"security_level_id"`
		}
		if json.Unmarshal(e.Meta.UpdatedFrom, &u) != nil {
			return ErrEgressDenied
		}
		if u.Level != nil {
			levels = append(levels, *u.Level)
		}
	}
	for _, l := range levels {
		if !p.IncludeRestricted || p.CanSee == nil || !p.CanSee(l) {
			return ErrEgressDenied
		}
	}
	return nil
}
