package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrStale: a row the plan expects to update is gone or changed since the snapshot (a concurrent status deletion); the publish rolls back.
var ErrStale = errors.New("publish: a workflow row changed while publishing")

// stmt is one statement of a batch; one means exactly one row must be affected.
type stmt struct {
	sql  string
	args []any
	one  bool
}

// run sends the statements as one batch in the publish transaction and fails on the first error.
func run(ctx context.Context, q db.Querier, ss []stmt) error {
	if len(ss) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, s := range ss {
		b.Queue(s.sql, s.args...)
	}
	br := q.SendBatch(ctx, b)
	for i, s := range ss {
		tag, err := br.Exec()
		if err != nil {
			_ = br.Close()
			return fmt.Errorf("publish: statement %d: %w", i, err)
		}
		if s.one && tag.RowsAffected() != 1 {
			_ = br.Close()
			err := apperr.Conflict(nil)
			err.Cause = ErrStale
			return err
		}
	}
	return br.Close()
}

// jsonOrNil is the jsonb argument of an optional map: no entries is SQL NULL.
func jsonOrNil(m map[string]string) any {
	if len(m) == 0 {
		return nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return raw
}

func rawOrNil(raw json.RawMessage) any {
	if emptyJSON(raw) {
		return nil
	}
	return []byte(raw)
}

func textOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}
