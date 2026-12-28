package authzinv

import (
	"github.com/google/uuid"
)

// Scope says what kind of access data a mutation touched (event payload `scopes`).
type Scope string

const (
	ScopeWorkspace Scope = "workspace"
	ScopeTeam      Scope = "team"
	ScopeUser      Scope = "user"
	ScopeCustomer  Scope = "customer"
)

func (s Scope) valid() bool {
	switch s {
	case ScopeWorkspace, ScopeTeam, ScopeUser, ScopeCustomer:
		return true
	}
	return false
}

// sharedScope: workspace, team and customer changes affect what many subjects share, so the roles epoch is raised; a user scope raises only the listed members.
func (s Scope) shared() bool { return s != ScopeUser }

// Mark is one mutation's contribution. Reason is a cause code (the first one of the transaction is the event's reason); Users are the members whose own
// access changed.
type Mark struct {
	Reason string
	Scopes []Scope
	Users  []uuid.UUID
}

const (
	// EventType is the catalogue name of the event.
	EventType = "authz.invalidated"
	// MaxUserIDs: more affected users than this and the event omits user_ids (clients refetch).
	MaxUserIDs = 100
	// MaxReasonLen bounds Mark.Reason.
	MaxReasonLen = 64
	// SysChannel is the change_log channel the SSE hub tails.
	SysChannel = "sys"
)

// Payload is the event payload (catalogue 3.21).
type Payload struct {
	V       int         `json:"v"`
	Reason  string      `json:"reason"`
	Scopes  []Scope     `json:"scopes"`
	UserIDs []uuid.UUID `json:"user_ids,omitempty"`
}

func validReason(r string) bool {
	if r == "" || len(r) > MaxReasonLen {
		return false
	}
	for _, c := range r {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == ':' || c == '-') {
			return false
		}
	}
	return true
}
