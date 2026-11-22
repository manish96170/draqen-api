package idempotency

import (
	"context"

	"github.com/google/uuid"
)

// CredentialRef is "apikey:<id>", "oauth:<grant>", "session:<id>"; internal scopes use Kind "system".
type CredentialRef struct{ Kind, ID string }

// Handle.Replay is nil when this call owns the key.
type Handle struct{ Replay *Stored }

type Stored struct {
	Status        int
	Headers       map[string]string
	ResourceRef   uuid.UUID
	LastSyncID    int64
	ChangeGroupID uuid.UUID
	ETag          string
	Body          []byte // non-issue resources only (R2-X3)
	ChunkResults  []byte // batch only: slim result of each committed chunk
}

type Store interface {
	// Begin: INSERT ... ON CONFLICT DO NOTHING; same key + other hash -> IdempotencyKeyReuse (409); in progress -> RequestInProgress (409).
	Begin(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, requestHash []byte) (Handle, error)
	// Withhold records the status only, never the body (reveal-once).
	Withhold(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, status int) error
	// Complete stores the response (<= 64 KB; larger: hash only, replay answers ReplayUnavailable).
	Complete(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, st Stored) error
	// Release deletes the claim on 5xx/panic so the client may retry.
	Release(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string) error
}
