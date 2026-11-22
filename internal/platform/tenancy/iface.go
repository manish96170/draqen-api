package tenancy

import (
	"context"

	"github.com/manish96170/draqen-api/internal/identity"
)

// Resolution uses the canonical identity types (declared in internal/identity/ports.go, extended only by additive fields).
type Resolution struct {
	Workspace identity.Workspace
	Member    identity.Membership
}

// Middleware resolves the workspace from the X-Draqen-Workspace header (hdr) or the principal's active workspace.
type Middleware interface {
	Resolve(ctx context.Context, p identity.Principal, hdr string) (Resolution, error)
}
