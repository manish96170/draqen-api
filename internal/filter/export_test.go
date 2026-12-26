package filter

import (
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// VisibilityForTest is the composed predicate of c narrowed by one layer group, in the shape the real composer emits. Test builds only.
func VisibilityForTest(c visibility.Composed, layer sqlb.Fragment) Visibility {
	return Visibility{where: c.And(layer)}
}
