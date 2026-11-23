package tenancy

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Resolver maps a workspace to its Placement (multi-company-deployment.md sections 4.1 to 4.3; F00 16.2, frozen by U42).
// Implementations cache (TTL 30 s, singleflight, negative cache, fail-static) and are safe for concurrent use.
// The database fence, not this cache, is authoritative for correctness.
type Resolver interface {
	// Resolve returns ErrUnknownTenant for unknown or deleted workspaces.
	Resolve(ctx context.Context, ws uuid.UUID) (Placement, error)
	BySlug(ctx context.Context, slug string) (Placement, error)
	// Invalidate is an accelerator: it drops a cached placement older than atLeastEpoch.
	Invalidate(ws uuid.UUID, atLeastEpoch int64)
	// List serves fan-out (filter by status, ring, database).
	List(ctx context.Context, f ListFilter) ([]Placement, error)
}

// ListFilter narrows List; empty fields match everything. ActiveSince is an activity hint, never used for correctness.
type ListFilter struct {
	Status      []Status
	Ring        []string
	DatabaseRef string
	ActiveSince time.Time
}
