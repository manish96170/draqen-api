package teams

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// LockMode is the row lock a read of a team takes.
type LockMode int

const (
	LockNone   LockMode = iota
	LockShare           // FOR SHARE: a parent that gets a child
	LockNoKey           // FOR NO KEY UPDATE: edits that keep the key
	LockUpdate          // FOR UPDATE: a key change
)

// Fields are the editable columns written by an update.
type Fields struct {
	Name                     string
	Description, Icon, Color *string
}

// Store is the table access of the teams service. Every call runs on the querier of a tenant transaction the caller opened, so RLS isolates the
// workspace; ws is still named in every statement.
type Store interface {
	// Get reads a live team; ErrNotFound when absent in the workspace of the transaction.
	Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, mode LockMode) (Team, error)
	IsMember(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (bool, error)
	NextSortKey(ctx context.Context, q db.Querier, ws uuid.UUID, parent *uuid.UUID) (string, error)
	// Insert maps a unique violation to ErrKeyTaken and a tree or check violation to ErrInvalidTree.
	Insert(ctx context.Context, q db.Querier, t Team) error
	// InsertClosure writes the self row and one row per ancestor of the parent.
	InsertClosure(ctx context.Context, q db.Querier, ws, id uuid.UUID, parent *uuid.UUID) error
	// Update writes the fields (and the key when non-nil) of the row at version and bumps the version; false when the row is not at that version.
	Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, version int, f Fields, key *string) (bool, error)
	AliasCount(ctx context.Context, q db.Querier, ws, team uuid.UUID) (int, error)
	// KeyKnown reports whether the key is a team key or an alias visible to the transaction (reserved rows included).
	KeyKnown(ctx context.Context, q db.Querier, ws uuid.UUID, key string) (bool, error)
	// SetKeyLocked sets key_locked_at once; it returns whether the team is live and whether this call set it.
	SetKeyLocked(ctx context.Context, q db.Querier, ws, id uuid.UUID) (live, set bool, err error)
	// KeyLocked reads the lock flag of a live team without a row lock.
	KeyLocked(ctx context.Context, q db.Querier, ws, id uuid.UUID) (live, locked bool, err error)
}

// Events stages team.* events on the unit of the transaction.
type Events interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// IssueCounts is supplied by F04 for the key impact; the teams service never reads another module's tables.
type IssueCounts interface {
	CountByTeam(ctx context.Context, q db.Querier, ws, team uuid.UUID) (int64, error)
}
