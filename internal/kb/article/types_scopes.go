// kb:authoring

package article

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

// ScopesInput is setKbArticleScopes (RULE-3): the whole list replaces the stored one. ExpectedVersion is required and positive (RULE-11).
type ScopesInput struct {
	ID              uuid.UUID
	Scopes          []scopes.Ref
	ExpectedVersion int
}

// ScopeView is one KbScope of an answer: the label is read-only, filled from the customer or tier name.
type ScopeView struct {
	ScopeType kb.ScopeType `json:"scope_type"`
	ScopeID   uuid.UUID    `json:"scope_id"`
	Label     string       `json:"label"`
}
