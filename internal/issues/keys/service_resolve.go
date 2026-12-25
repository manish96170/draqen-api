package keys

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

var ErrResolverUnavailable = errors.New("keys: resolver unavailable")

// Reference is the future actor-visible result. No Reference is returned by
// this seam until the owner resolves the key-namespace precedence question.
type Reference struct {
	ID                  uuid.UUID
	CanonicalIdentifier string
	MovedTo             *string
}

// Resolve is deliberately unavailable for every input, including UUIDs and
// visible current keys. It does not query, call a provider, or attempt a
// fallback: RLS can hide a current key while exposing an old-key target.
// Production needs the F22 full visibility provider and an approved resolution
// of QB-4 before it can return anything. The visibility argument is reserved
// for that integration and is not an authorization substitute.
func Resolve(context.Context, db.Tx, reqctx.Actor, string, visibility.Composer) (Reference, error) {
	return Reference{}, ErrResolverUnavailable
}
