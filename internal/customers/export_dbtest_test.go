//go:build dbtest

package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// BindForTest is the cursor binding of a list as the service computes it (the test decodes the sealed token with it).
func BindForTest(a reqctx.Actor, ws uuid.UUID, q ListQuery, financial bool) []byte {
	s, _ := specOf(q)
	return bindOf(actorKey(a, financial), ws, s.Query)
}

// SetAfterRead installs the seam between the scope read and the lock of an update.
func (s *Service) SetAfterRead(f func()) { s.afterRead = f }

// ActorKeyForTest is the principal part of the cursor binding of a non-financial list.
func ActorKeyForTest(a reqctx.Actor) string { return actorKey(a, false) }
