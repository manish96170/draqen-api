// Package keys contains the non-production F04-U04 key seams.
package keys

import (
	"context"
	"errors"
	"reflect"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	ErrCounterInput = errors.New("keys: invalid counter input or transaction")
	ErrTeamLock     = errors.New("keys: team key lock unavailable or failed")
	ErrAllocation   = errors.New("keys: counter allocation failed")
)

// TeamLocker is the F03-09 Teams.LockKey dependency. It must use the supplied
// transaction, be idempotent, and never commit. No production implementation
// is supplied here.
type TeamLocker func(context.Context, db.Tx, uuid.UUID, uuid.UUID) error

const insertCounter = `INSERT INTO team_counters (workspace_id, team_id) VALUES ($1, $2) ON CONFLICT (team_id) DO NOTHING`
const advanceCounter = `UPDATE team_counters SET next_number = next_number + $3 WHERE workspace_id = $1 AND team_id = $2 RETURNING next_number - $3`

// Allocate reserves n numbers in the caller's transaction and returns the first.
// It is not a production create path: namespace collisions remain unresolved.
// Call after validation and the status lock, before issue rows and sync_id. The
// caller must propagate errors and roll back. A failed provider or SQL operation
// also installs a pre-commit failure so db.WithTx cannot commit an ignored error.
func Allocate(ctx context.Context, tx db.Tx, ws, team uuid.UUID, n int64, lock TeamLocker) (int64, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if nilTx(tx) || !ok || !ti.Writes || ws == uuid.Nil || team == uuid.Nil || n < 1 || ti.Workspace != ws || !db.SameTx(ti.Q, tx) {
		return 0, ErrCounterInput
	}
	p, ok := tx.(db.Participating)
	if !ok {
		return 0, ErrCounterInput
	}
	if lock == nil {
		return 0, abort(p, ErrTeamLock)
	}
	if err := lock(ctx, tx, ws, team); err != nil {
		return 0, abort(p, &operationError{ErrTeamLock, err})
	}
	if _, err := tx.Exec(ctx, insertCounter, ws, team); err != nil {
		return 0, abort(p, &operationError{ErrAllocation, err})
	}
	var first int64
	if err := tx.QueryRow(ctx, advanceCounter, ws, team, n).Scan(&first); err != nil {
		return 0, abort(p, &operationError{ErrAllocation, err})
	}
	if first < 1 {
		return 0, abort(p, ErrAllocation)
	}
	return first, nil
}

func abort(p db.Participating, err error) error {
	p.BeforeCommit(func(context.Context) error { return err })
	return err
}

// Keep SQLSTATE and cancellation available for db.WithTx retry without logging
// provider or database text, which may contain tenant data.
type operationError struct{ kind, cause error }

func (e *operationError) Error() string   { return e.kind.Error() }
func (e *operationError) Unwrap() []error { return []error{e.kind, e.cause} }

func nilTx(tx db.Tx) bool {
	if tx == nil {
		return true
	}
	v := reflect.ValueOf(tx)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
