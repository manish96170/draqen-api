package fields

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Store reads and writes custom_field_defs, custom_field_options and the usage sources. Every call runs on the querier of a tenant
// transaction and filters by workspace; a missing row is ErrNotFound.
type Store interface {
	Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, lock bool) (Def, error)
	List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery, afterSort string, afterID uuid.UUID, limit int) ([]Def, error)
	CountLive(ctx context.Context, q db.Querier, ws uuid.UUID) (int, error)
	LastSortKey(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
	// Insert returns false when the key is taken (unique index), whoever holds it.
	Insert(ctx context.Context, q db.Querier, ws, by uuid.UUID, d Def) (bool, error)
	Update(ctx context.Context, q db.Querier, ws uuid.UUID, d Def) error
	SetArchived(ctx context.Context, q db.Querier, ws, id uuid.UUID, archived bool) error
	Options(ctx context.Context, q db.Querier, ws uuid.UUID, fields []uuid.UUID) (map[uuid.UUID][]Option, error)
	InsertOption(ctx context.Context, q db.Querier, ws, field uuid.UUID, o Option) error
	UpdateOption(ctx context.Context, q db.Querier, ws uuid.UUID, o Option) error
	// LockingJob is the field_change_jobs row (queued or running) that holds the field, nil when none does.
	LockingJob(ctx context.Context, q db.Querier, ws, id uuid.UUID) (*uuid.UUID, error)
	CountValues(ctx context.Context, q db.Querier, ws uuid.UUID, d Def, cap int) (int, error)
	References(ctx context.Context, q db.Querier, ws, id uuid.UUID, limit int) ([]Reference, error)
	Layers(ctx context.Context, q db.Querier, ws, id uuid.UUID, limit int) ([]Layer, error)
}

// Bumper bumps config_epochs.fields_epoch in the transaction (config.Bump in production): the cached effective configs of F06-11 are stale
// from the same commit as the definition change. It is lock-order step 1, so a write takes it before any domain row.
type Bumper interface {
	Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) error
}

// Emitter stages an event in the transaction (events.From(tx).Emit in production).
type Emitter interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Limits is the part of entitlements.Service that counts a plan limit.
type Limits interface {
	CheckLimit(ctx context.Context, ws uuid.UUID, key string, current, adding int64) error
}

// Sealer signs and opens list cursors (*cursorkey.Ring). A nil Sealer makes lists answer 503.
type Sealer interface {
	Seal(purpose string, bind, payload []byte) (string, error)
	Open(purpose string, bind []byte, token string) ([]byte, error)
}
