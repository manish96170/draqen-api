// kb:authoring

package category

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

// ScopesInput is setKbCategoryScopes (RULE-3): the whole list replaces the stored one. ExpectedVersion 0 skips the check (the contract keeps it
// optional here, as for the other category writers); a negative one is 422.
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

// Scoped is the answer of SetScopes: the category with its audience_scopes (never nil).
type Scoped struct {
	kb.Category
	Scopes []ScopeView
}
