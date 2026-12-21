// kb:authoring

package category

import (
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

// Sibling is a live category under the same parent and language, in sort_key order.
type Sibling struct {
	ID  uuid.UUID
	Key string
}

// PlanSortKey is the fractional sort key of a category placed after afterID and/or before beforeID among sibs (the category itself is not
// in sibs). With neither it goes last. The key is computed here, never by the client (contract moveKbCategory).
func PlanSortKey(sibs []Sibling, beforeID, afterID *uuid.UUID) (string, error) {
	lo, hi := "", ""
	if len(sibs) > 0 && beforeID == nil && afterID == nil {
		lo = sibs[len(sibs)-1].Key
	}
	if afterID != nil {
		i := indexOf(sibs, *afterID)
		if i < 0 {
			return "", fieldErr("after_id", "not_a_sibling", "after_id is not a sibling.")
		}
		lo = sibs[i].Key
		if i+1 < len(sibs) {
			hi = sibs[i+1].Key
		}
	}
	if beforeID != nil {
		i := indexOf(sibs, *beforeID)
		if i < 0 {
			return "", fieldErr("before_id", "not_a_sibling", "before_id is not a sibling.")
		}
		hi = sibs[i].Key
		if afterID == nil && i > 0 {
			lo = sibs[i-1].Key
		}
	}
	k, err := fracindex.TryBetween(lo, hi)
	switch {
	case errors.Is(err, fracindex.ErrOrder):
		return "", fieldErr("before_id", "order", "before_id and after_id are not adjacent siblings in that order.")
	case err != nil:
		return "", err
	}
	return k, nil
}

func indexOf(s []Sibling, id uuid.UUID) int {
	for i, x := range s {
		if x.ID == id {
			return i
		}
	}
	return -1
}
