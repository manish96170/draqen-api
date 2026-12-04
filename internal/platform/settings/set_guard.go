package settings

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrWriteRolledBack: a settings write was undone by a rollback to a savepoint after its event was staged. The event unit and the commit hooks keep
// their state across a savepoint rollback, so committing would publish a change that did not happen; the commit is refused instead.
var ErrWriteRolledBack = errors.New("settings: a settings write was rolled back to a savepoint after its event was staged; the transaction cannot commit")

const rowVersionSQL = `SELECT version FROM settings WHERE workspace_id = $1 AND id = $2`

type staged struct {
	id      uuid.UUID
	version int
	exists  bool // false: the row was deleted (Reset)
}

type writeLog struct {
	mu     sync.Mutex
	ws     uuid.UUID
	writes []staged
}

type writeLogKey struct{}

// track records the row version an event was staged for. The first call of a transaction registers a before-commit check: for every row, the staged
// versions must be strictly increasing (a repeat means an earlier write was rolled back in between) and the last one must be what the database
// holds now (the row at that version, or no row after a Reset). The check reads the rows themselves, so it follows savepoints; a transaction that
// cannot host participants is refused (fail closed).
func (e *Engine) track(ctx context.Context, tx db.Tx, ws, id uuid.UUID, version int, exists bool) error {
	p, ok := tx.(db.Participating)
	if !ok {
		return fmt.Errorf("%w: the transaction cannot host a commit check", ErrNotConfigured)
	}
	fresh := false
	l := p.Participant(writeLogKey{}, func() any { fresh = true; return &writeLog{ws: ws} }).(*writeLog)
	if fresh {
		p.BeforeCommit(func(ctx context.Context) error { return l.verify(ctx, tx) })
	}
	l.mu.Lock()
	l.writes = append(l.writes, staged{id, version, exists})
	l.mu.Unlock()
	return nil
}

func (l *writeLog) verify(ctx context.Context, tx db.Tx) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	last := map[uuid.UUID]staged{}
	for _, w := range l.writes {
		if prev, seen := last[w.id]; seen && (w.version <= prev.version || !prev.exists) {
			return ErrWriteRolledBack
		}
		last[w.id] = w
	}
	for id, w := range last {
		var v int
		err := queryRow(ctx, tx, rowVersionSQL, l.ws, id).Scan(&v)
		switch {
		case errors.Is(err, pgx.ErrNoRows) && !w.exists:
		case err != nil:
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrWriteRolledBack
			}
			return err
		case !w.exists || v != w.version:
			return ErrWriteRolledBack
		}
	}
	return nil
}
