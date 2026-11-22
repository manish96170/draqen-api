package idempotency

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// CredentialRef is "apikey:<id>", "oauth:<grant>", "session:<id>"; internal scopes use Kind "system".
type CredentialRef struct{ Kind, ID string }

// Handle.Replay is nil when this call owns the key. Checkpoints lists, in chunk order, the slim results of chunks already committed by an
// earlier attempt of the same logical request (batch only); the owner runs only the chunks after them.
type Handle struct {
	Replay      *Stored
	Checkpoints [][]byte
}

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

// Claim states: in_progress (owned), resumable (owner gone, checkpoints kept), complete, withheld.
type Store interface {
	// Begin: INSERT ... ON CONFLICT DO NOTHING; same key + other hash -> IdempotencyKeyReuse (409); in progress -> RequestInProgress (409).
	// A resumable claim is re-owned atomically and returned with its Checkpoints.
	Begin(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, requestHash []byte) (Handle, error)
	// Checkpoint records the slim result of chunk index (0-based, consecutive) inside the chunk's own transaction tx, so the result commits
	// or rolls back together with the chunk (F04 batch, R2-X3). Re-recording the same index with the same bytes is a no-op; a gap is an error.
	Checkpoint(ctx context.Context, tx db.Tx, ws uuid.UUID, cred CredentialRef, scope, key string, index int, result []byte) error
	// Withhold records the status only, never the body (reveal-once).
	Withhold(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, status int) error
	// Complete stores the response (<= 64 KB; larger: hash only, replay answers ReplayUnavailable).
	Complete(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string, st Stored) error
	// Release gives the claim up on 5xx/panic: without checkpoints the claim is deleted so the client may retry; with committed checkpoints
	// the claim becomes resumable and keeps them, so a retry never re-runs a committed chunk.
	Release(ctx context.Context, ws uuid.UUID, cred CredentialRef, scope, key string) error
}
