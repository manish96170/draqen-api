package fieldcfg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrBadMatrixDeps: a mandatory collaborator of the matrix service or the publish domain is nil.
var ErrBadMatrixDeps = errors.New("fieldcfg: missing matrix dependency")

// LiveRow is a stored field_configs row with its identity.
type LiveRow struct {
	ID      uuid.UUID
	Version int
	Row
}

// DraftInfo is the open draft of the domain "fields" (one per workspace, D-wfc-1).
type DraftInfo struct {
	ID      uuid.UUID
	Version int
	Status  string
	Doc     json.RawMessage
}

// VersionRow is one config_versions row of the domain; Snapshot is set by Version only.
type VersionRow struct {
	Number      int
	Source      string
	Comment     *string
	PublishedBy *uuid.UUID
	PublishedAt string
	Snapshot    json.RawMessage
}

// Store reads and writes field_configs and the version rows of the domain. Every call filters by workspace on the querier of a tenant
// transaction. A read error is an error of the caller, never an empty answer.
type Store interface {
	Rows(ctx context.Context, q db.Querier, ws uuid.UUID) ([]LiveRow, error)
	Exist(ctx context.Context, q db.Querier, ws uuid.UUID, kind string, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	ScopeExists(ctx context.Context, q db.Querier, ws uuid.UUID, sc ScopeRef) (bool, error)
	DraftOf(ctx context.Context, q db.Querier, ws uuid.UUID) (DraftInfo, bool, error)
	LockDraft(ctx context.Context, tx db.Tx, ws uuid.UUID) (DraftInfo, bool, error)
	Versions(ctx context.Context, q db.Querier, ws uuid.UUID, first, before int) ([]VersionRow, error)
	Version(ctx context.Context, q db.Querier, ws uuid.UUID, number int) (VersionRow, bool, error)
	Write(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error
	Refs(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan, f Facts) error
	Epoch(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error)
	Defs(ctx context.Context, q db.Querier, ws uuid.UUID) ([]DefInfo, error)
	CountMissing(ctx context.Context, q db.Querier, ws uuid.UUID, fieldID uuid.UUID, team, typ *uuid.UUID, limit int) (int, error)
}

// DefaultChecker validates a static default against the type_config of its field (fields.CheckValue lives in internal/fields, which imports this
// package, so the check is injected). It returns the approved code of the failure, "" when the value passes.
type DefaultChecker interface {
	Check(ctx context.Context, q db.Querier, ws uuid.UUID, f FieldFact, raw json.RawMessage) (code string, err error)
	OptionArchived(ctx context.Context, q db.Querier, ws uuid.UUID, f FieldFact, option uuid.UUID) (exists, archived bool, err error)
}

// Jobs enqueues fields.recompute in the publish transaction.
type Jobs interface {
	EnqueueRecompute(ctx context.Context, tx db.Tx, ws uuid.UUID) error
}

// DefInfo is a custom field definition as the matrix and the validation need it (archived ones included).
type DefInfo struct {
	CustomDef
	TypeConfig json.RawMessage
	NameI18n   map[string]string
	IsRole     bool
}
