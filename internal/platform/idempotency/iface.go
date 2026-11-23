package idempotency

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// CredentialRef is "apikey:<id>", "oauth:<grant>", "session:<id>"; internal scopes use Kind "system".
type CredentialRef struct{ Kind, ID string }

// Key is the claim key (PK of idempotency_keys): workspace, credential, scope and the client key (1..255 chars).
type Key struct {
	Workspace  uuid.UUID
	Credential CredentialRef
	Scope      string
	Value      string
}

// Claim is the ownership token of one Begin: Gen is the fencing token, a fresh random value for every Begin that owns the key and for every takeover (never reused, so a deleted and re-created row cannot be mistaken for the old claim). Every state-changing call carries it
// and the store applies it only while Gen is still the stored one, so a stale owner can neither checkpoint, complete nor release.
type Claim struct {
	Key Key
	Gen int64
}

// Handle: Replay is nil when this call owns the key (Claim is then valid). Checkpoints lists, in chunk order, the slim results of the chunks
// committed by an earlier owner of the same logical request (batch only); the new owner runs only the chunks after them.
type Handle struct {
	Claim       Claim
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

var (
	// ErrClaimLost: the claim was taken over, released or expired; the caller must stop and write nothing more (map to 409 request_in_progress).
	ErrClaimLost = errors.New("idempotency: claim lost (taken over, released or expired)")
	// ErrCheckpointAfterSeal: Checkpoint must run before events.Emitter.Seal (DEC-2: after Seal only inserts may follow).
	ErrCheckpointAfterSeal = errors.New("idempotency: checkpoint after Seal")
	// ErrCheckpointGap: index is not the next consecutive chunk. ErrCheckpointConflict: index exists with different bytes.
	ErrCheckpointGap      = errors.New("idempotency: checkpoint index is not consecutive")
	ErrCheckpointConflict = errors.New("idempotency: checkpoint index already recorded with other bytes")
)

// Options configures the Postgres store. Lease is how long an owner holds a claim without Begin, Extend or Checkpoint renewing it (default 30 s).
type Options struct {
	Lease time.Duration
	// Placements resolves the placement of a workspace; required in multi_db (db.ErrNoPlacement otherwise), nil in single_db.
	Placements tenancy.Resolver
}

// Store is crash safe by lease and fencing. A claim is in_progress while its lease runs; a dead owner stops renewing and Begin re-owns the
// claim atomically once the lease expired (Gen+1, Checkpoints returned), so no Release is needed to recover. Committed checkpoints live in the
// claim row and are kept until the row's 24 h expiry; after that the key is new.
type Store interface {
	// Begin: INSERT ... ON CONFLICT DO NOTHING. Same key and other hash: IdempotencyKeyReuse (409). Lease running: RequestInProgress (409).
	// Lease expired: takeover as above. Complete: Replay set. Withheld (reveal-once) or oversized (> 64 KB) response: a *apperr.Error with
	// CodeReplayUnavailable (409), never a Replay, so an empty successful replay stays distinguishable.
	Begin(ctx context.Context, k Key, requestHash []byte) (Handle, error)
	// Extend renews the lease of a long request (heartbeat). ErrClaimLost when fenced out.
	Extend(ctx context.Context, c Claim) error
	// Checkpoint records the slim result of chunk index (0-based, consecutive, at most once per transaction) inside the chunk transaction tx
	// as an UPDATE guarded by Gen, so the result commits or rolls back with the chunk and a stale owner's chunk rolls back (ErrClaimLost).
	// It runs BEFORE events.Emitter.Seal (ErrCheckpointAfterSeal otherwise), so the result never contains the chunk's sync_id: the request's
	// LastSyncID is read at Complete from the max sync_id of the change_log rows of the request's ChangeGroupID (insert-only, DEC-2 safe).
	// The same index with the same bytes is a no-op (ErrCheckpointConflict otherwise); a gap is ErrCheckpointGap.
	Checkpoint(ctx context.Context, tx db.Tx, c Claim, index int, result []byte) error
	// Withhold records the status only, never the body (reveal-once).
	Withhold(ctx context.Context, c Claim, status int) error
	// Complete stores the response (<= 64 KB; larger: hash only, replay answers ReplayUnavailable).
	Complete(ctx context.Context, c Claim, st Stored) error
	// Release gives the claim up on 5xx/panic: without checkpoints the claim is deleted so the client may retry at once; with committed
	// checkpoints its lease is ended (takeover allowed) and the checkpoints are kept, so a retry never re-runs a committed chunk.
	Release(ctx context.Context, c Claim) error
}
