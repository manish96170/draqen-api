//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// idOracleCheck (U65-3): a caller cannot choose the id, so a unique-index conflict on (workspace_id, id) cannot reveal the id of a row another user owns.
func idOracleCheck(e *env, t testing.TB) string {
	b, known := uuid.New(), uuid.New()
	err := cursorAs(t, e, "draqen_app", wsA, b, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO user_cursors (workspace_id, user_id, id) VALUES ($1, $2, $3)`, wsA, b, known)
		return err
	})
	if err != nil {
		return "insert with a chosen id: " + err.Error()
	}
	for _, id := range []uuid.UUID{known, uuid.New()} {
		a := uuid.New() // a fresh member per probe: the second insert of one member would be that member's own conflicting row
		var got uuid.UUID
		err = cursorAs(t, e, "draqen_app", wsA, a, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO user_cursors (workspace_id, user_id, id) VALUES ($1, $2, $3) RETURNING id`, wsA, a, id).Scan(&got)
		})
		if err != nil {
			return fmt.Sprintf("insert with the hidden id=%v: %v (a hidden id must not be distinguishable)", id == known, err)
		}
		if got == id {
			return "the caller's id was stored"
		}
	}
	return ""
}

// maxCheck (U65-4): a cursor at the bigint limit can be kept (a no-op update) but not raised, and cannot go back; the trigger decides, not an overflow.
func maxCheck(e *env, t testing.TB) string {
	mx, ctx := uuid.New(), context.Background()
	tx, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range []string{
		`SET LOCAL session_replication_role = replica`,
		`INSERT INTO user_cursors (workspace_id, user_id, seq) VALUES ('` + wsA.String() + `', '` + mx.String() + `', 9223372036854775807)`,
		`SET LOCAL session_replication_role = origin`,
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			return s + ": " + err.Error()
		}
	}
	if rows, st := cursorTry(ctx, tx, `UPDATE user_cursors SET seq = seq WHERE user_id = $1`, mx); rows != 1 || st != "" {
		return fmt.Sprintf("keep at the maximum: rows %d state %q", rows, st)
	}
	if rows, st := cursorTry(ctx, tx, `UPDATE user_cursors SET seq = seq + 1 WHERE user_id = $1`, mx); rows != 0 || st == "" {
		return fmt.Sprintf("increment at the maximum: rows %d state %q, want a refusal", rows, st)
	}
	if rows, st := cursorTry(ctx, tx, `UPDATE user_cursors SET seq = 1 WHERE user_id = $1`, mx); rows != 0 || st != "23514" {
		return fmt.Sprintf("step back from the maximum: rows %d state %q", rows, st)
	}
	return ""
}
