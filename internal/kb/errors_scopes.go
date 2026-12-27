package kb

import (
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Problem codes and i18n keys of the audience scopes (RULE-3).
const (
	CodeScopeUnknown = "kb.scope_unknown"
	KeyScopeUnknown  = "kb.error.scope_unknown"
	KeyScopeInvalid  = "kb.error.scope_invalid"
	KeyScopesTooMany = "kb.error.scopes_too_many"
)

func scopeField(i int) string { return "scopes[" + strconv.Itoa(i) + "]" }

// ScopeUnknown is the ONE 422 of a scope id that is not usable: unknown, of another workspace, deleted, merged away or archived all answer the
// same, naming only the list index (no existence probing).
func ScopeUnknown(i int) *apperr.Error {
	return field(scopeField(i), CodeScopeUnknown, KeyScopeUnknown, "The scope is not available.")
}

// ScopeInvalid is 422 for an entry with a scope_type outside customer|tier or a nil scope_id.
func ScopeInvalid(i int) *apperr.Error {
	return field(scopeField(i), "invalid", KeyScopeInvalid, "The scope is not valid.")
}

// ScopesTooMany is 422 for more than MaxScopes entries.
func ScopesTooMany() *apperr.Error {
	return field("scopes", "too_many", KeyScopesTooMany, "Too many scopes.")
}
