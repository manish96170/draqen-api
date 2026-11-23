package router

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

type idemKey struct{}

// IdempotencyClaim is what IdempotencyMW leaves in the context of the request that owns the key: the claim for Extend, Checkpoint, and
// the checkpoints of an earlier owner (batch resume). Record tells the middleware which resource the request created or changed, so an
// IdemReference route can store ids instead of a body. Added by U17 (unapproved extra; the spec names no handler-side accessor).
type IdempotencyClaim struct {
	h idempotency.Handle

	mu       sync.Mutex
	ref, grp uuid.UUID
	lastSync int64
}

// IdempotencyFrom returns the claim of the request, false when the route is not idempotent or no key was sent.
func IdempotencyFrom(ctx context.Context) (*IdempotencyClaim, bool) {
	c, ok := ctx.Value(idemKey{}).(*IdempotencyClaim)
	return c, ok
}

func (c *IdempotencyClaim) Claim() idempotency.Claim { return c.h.Claim }

// Checkpoints are the slim chunk results committed by an earlier owner, in chunk order (copies).
func (c *IdempotencyClaim) Checkpoints() [][]byte {
	out := make([][]byte, len(c.h.Checkpoints))
	for i, b := range c.h.Checkpoints {
		out[i] = append([]byte(nil), b...)
	}
	return out
}

// Record stores the ids the replay needs. lastSyncID may be 0 (the Draqen-Sync-Id response header is used then).
func (c *IdempotencyClaim) Record(resource, changeGroup uuid.UUID, lastSyncID int64) {
	c.mu.Lock()
	c.ref, c.grp, c.lastSync = resource, changeGroup, lastSyncID
	c.mu.Unlock()
}

func (c *IdempotencyClaim) recorded() (uuid.UUID, uuid.UUID, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ref, c.grp, c.lastSync
}
