//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func isolationCheck(e *env, t testing.TB) string {
	u, v := uuid.New(), uuid.New()
	if m := bumps(t, e, bumpSpec{wsA, u, 2}, bumpSpec{wsA, v, 1}, bumpSpec{wsB, u, 1}); m != "" {
		return m
	}
	for _, c := range []struct {
		name  string
		ws, u uuid.UUID
		want  int
	}{{"user u, own workspace", wsA, u, 1}, {"user v, own workspace", wsA, v, 1}, {"user u, workspace B", wsB, u, 1}, {"unknown user", wsA, uuid.New(), 0}, {"no user", wsA, uuid.Nil, 0}} {
		if n, err := cursorCount(t, e, "draqen_app", c.ws, c.u); err != nil || n != c.want {
			return fmt.Sprintf("%s sees %d rows (%v), want %d", c.name, n, err, c.want)
		}
	}
	bare := e.conn(t, "draqen_app", "draqen")
	var n int
	if err := bare.QueryRow(context.Background(), `SELECT count(*) FROM user_cursors`).Scan(&n); err != nil || n != 0 {
		return fmt.Sprintf("a bare session sees %d rows (%v)", n, err)
	}
	if _, err := bare.Exec(context.Background(), `INSERT INTO user_cursors (workspace_id, user_id) VALUES ($1, $2)`, wsA, u); sqlState(err) != "42501" {
		return fmt.Sprintf("a bare session insert: %v", err)
	}
	for _, role := range []string{"draqen_worker", "draqen_system", "draqen_reporting", "draqen_authn", "draqen_public"} {
		if _, err := cursorCount(t, e, role, wsA, u); sqlState(err) != "42501" {
			return fmt.Sprintf("%s read: %v, want 42501", role, err)
		}
	}
	return ""
}

func forgeryCheck(e *env, t testing.TB) string {
	u, v := uuid.New(), uuid.New()
	if m := bumps(t, e, bumpSpec{wsA, u, 2}, bumpSpec{wsA, v, 3}); m != "" {
		return m
	}
	var msg string
	err := cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) error {
		for _, c := range []struct {
			name, sql string
			args      []any
			rows      int64
			state     string
		}{
			{"insert for another user", `INSERT INTO user_cursors (workspace_id, user_id) VALUES ($1, $2)`, []any{wsA, v}, 0, "42501"},
			{"insert for another workspace", `INSERT INTO user_cursors (workspace_id, user_id) VALUES ($1, $2)`, []any{wsB, u}, 0, "42501"},
			{"insert with a chosen seq for another user", `INSERT INTO user_cursors (workspace_id, user_id, seq) VALUES ($1, $2, 99)`, []any{wsA, uuid.New()}, 0, "42501"},
			{"second row of the own cursor", `INSERT INTO user_cursors (workspace_id, user_id, seq) VALUES ($1, $2, 99)`, []any{wsA, u}, 0, "23505"},
			{"update of another user", `UPDATE user_cursors SET seq = seq + 1 WHERE user_id = $1`, []any{v}, 0, ""},
			{"jump of five", `UPDATE user_cursors SET seq = seq + 5`, nil, 0, "23514"},
			{"update that keeps the value", `UPDATE user_cursors SET seq = seq`, nil, 1, ""},
			{"step back", `UPDATE user_cursors SET seq = seq - 1`, nil, 0, "23514"},
			{"reset to zero", `UPDATE user_cursors SET seq = 0`, nil, 0, "23514"},
			{"update of the owner column", `UPDATE user_cursors SET user_id = $1`, []any{v}, 0, "42501"},
			{"delete", `DELETE FROM user_cursors`, nil, 0, "42501"},
			{"truncate", `TRUNCATE user_cursors`, nil, 0, "42501"},
			{"update by the step of one", `UPDATE user_cursors SET seq = seq + 1`, nil, 1, ""},
		} {
			if rows, st := cursorTry(ctx, tx, c.sql, c.args...); rows != c.rows || st != c.state {
				msg = fmt.Sprintf("%s: rows %d state %q, want %d %q", c.name, rows, st, c.rows, c.state)
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return err.Error()
	}
	if msg == "" {
		if got := scalarOf(e, t, `SELECT seq::text FROM user_cursors WHERE workspace_id = $1 AND user_id = $2`, wsA, v); got != "3" {
			msg = "another user's cursor moved to " + got
		}
	}
	return msg
}
