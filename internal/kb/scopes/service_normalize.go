// kb:authoring

package scopes

import (
	"bytes"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Ref is one requested audience scope: a customer or a customer tier.
type Ref struct {
	Type kb.ScopeType
	ID   uuid.UUID
}

// Normalize validates the shape of a scope list and returns it deduplicated and ordered by (type, id). More than kb.MaxScopes entries are
// refused as sent (the contract maxItems); an entry with a type outside customer|tier or a nil id is refused by its index. It reads no
// database; ValidateRefs checks the ids. The input is not modified. An empty list is valid (no scopes).
func Normalize(in []Ref) ([]Ref, *apperr.Error) {
	if len(in) > kb.MaxScopes {
		return nil, kb.ScopesTooMany()
	}
	out := make([]Ref, 0, len(in))
	for i, s := range in {
		if (s.Type != kb.ScopeCustomer && s.Type != kb.ScopeTier) || s.ID == uuid.Nil {
			return nil, kb.ScopeInvalid(i)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Ref) int {
		if a.Type != b.Type {
			if a.Type < b.Type {
				return -1
			}
			return 1
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	return slices.Compact(out), nil
}
