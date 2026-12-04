//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/usercursor"
)

// noSyncCheck: cursor writes leave every shared sync row as it was (workspace_sync, change_log, outbox, audit, inbox, jobs), also for a workspace that has no sync row.
func noSyncCheck(e *env, t testing.TB) string {
	fresh, u := uuid.New(), uuid.New()
	probe := `SELECT (SELECT count(*) FROM workspace_sync) || '|' || (SELECT coalesce(string_agg(w::text, ','), '') FROM workspace_sync w) || '|' || (SELECT count(*) FROM change_log) || '|' ||
	  (SELECT count(*) FROM outbox) || '|' || (SELECT count(*) FROM audit_log) || '|' || (SELECT count(*) FROM consumer_inbox) || '|' || (SELECT count(*) FROM jobs)`
	before := scalarOf(e, t, probe)
	if m := bumps(t, e, bumpSpec{wsA, u, 3}, bumpSpec{fresh, u, 2}); m != "" {
		return m
	}
	if after := scalarOf(e, t, probe); after != before {
		return fmt.Sprintf("a cursor write changed a shared row: before %q after %q", before, after)
	}
	if got := scalarOf(e, t, `SELECT count(*)::text FROM workspace_sync WHERE workspace_id = $1`, fresh); got != "0" {
		return "a workspace without a sync row got one"
	}
	return ""
}

func apiCheck(e *env, t testing.TB) string {
	u, v := uuid.New(), uuid.New()
	var got [4]int64
	err := cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) (err error) {
		if got[0], err = usercursor.Read(ctx, tx, wsA, u); err != nil {
			return err
		}
		got[1], _ = usercursor.Bump(ctx, tx, wsA, u)
		got[2], _ = usercursor.Bump(ctx, tx, wsA, u)
		_, _ = tx.Exec(ctx, `SAVEPOINT s`)
		_, _ = usercursor.Bump(ctx, tx, wsA, u)
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`)
		got[3], err = usercursor.Read(ctx, tx, wsA, u)
		return err
	})
	if err != nil || got != [4]int64{0, 1, 2, 2} {
		return fmt.Sprintf("read, bump, bump, bump rolled back to a savepoint, read: %v (%v), want [0 1 2 2]", got, err)
	}
	err = cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) error {
		if cur, ch, err := usercursor.Since(ctx, tx, wsA, u, 1); err != nil || cur != 2 || !ch {
			return fmt.Errorf("since 1: (%d, %v, %v)", cur, ch, err)
		}
		if _, _, err := usercursor.Since(ctx, tx, wsA, u, 3); err == nil {
			return fmt.Errorf("a cursor ahead of the server was accepted")
		}
		return nil
	})
	if err != nil {
		return err.Error()
	}
	return concurrentBumps(e, t, v)
}

// concurrentBumps: 8 connections of one member bump 5 times each; the row lock serialises them and no bump is lost.
func concurrentBumps(e *env, t testing.TB, v uuid.UUID) string {
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- bumps(t, e, bumpSpec{wsA, v, 5})
		}()
	}
	wg.Wait()
	close(errs)
	for m := range errs {
		if m != "" {
			return "concurrent " + m
		}
	}
	if s := scalarOf(e, t, `SELECT seq::text FROM user_cursors WHERE workspace_id = $1 AND user_id = $2`, wsA, v); s != "40" {
		return "8 writers x 5 bumps left " + s + ", want 40"
	}
	return ""
}

// triggerCheck runs as the superuser (any grant mutation is out of the way): the trigger alone fixes the start value and the step.
func triggerCheck(e *env, t testing.TB) string {
	ctx := context.Background()
	tx, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var seq int64
	if err := tx.QueryRow(ctx, `INSERT INTO user_cursors (workspace_id, user_id, seq) VALUES ($1, $2, 99) RETURNING seq`, wsA, uuid.New()).Scan(&seq); err != nil || seq != 1 {
		return fmt.Sprintf("a written start value 99 gave %d (%v), want 1", seq, err)
	}
	if rows, st := cursorTry(ctx, tx, `UPDATE user_cursors SET seq = seq + 2`); rows != 0 || st != "23514" {
		return fmt.Sprintf("a jump of two: rows %d state %q", rows, st)
	}
	return ""
}
