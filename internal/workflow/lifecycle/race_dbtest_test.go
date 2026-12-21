//go:build dbtest

package lifecycle_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const sqlBind = `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id, position) VALUES ($1, $2, $3, $4, 2)`
const sqlBound = `SELECT count(*) FROM team_issue_types t JOIN workflows w ON w.workspace_id = t.workspace_id AND w.id = t.workflow_id WHERE w.archived_at IS NOT NULL`
const sqlWaiting = `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`

// blocked waits until a second session waits on a lock; the interleaving is driven by the lock, not by time.
func (r *rig) blocked(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := r.tx(t, true, func(ctx context.Context, tx db.Tx) error { return tx.QueryRow(ctx, sqlWaiting).Scan(&n) }); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatal("the second transaction never waited on the first")
}

func (r *rig) archivedAndBound(t *testing.T) (n int) {
	t.Helper()
	if err := r.tx(t, true, func(ctx context.Context, tx db.Tx) error { return tx.QueryRow(ctx, sqlBound).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

// Order 1: the binding is written first and not yet committed; the archive waits, then counts it and refuses.
func TestBindThenArchiveRefuses(t *testing.T) {
	r := newRig(t)
	s, _ := realService(t)
	release := make(chan struct{})
	bound := make(chan error, 1)
	done := make(chan error, 1)
	go func() {
		done <- r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
			if _, err := tx.Exec(ctx, sqlBind, did("ws"), did("t"), did("tb"), did("free")); err != nil {
				bound <- err
				return err
			}
			bound <- nil
			<-release
			return nil
		})
	}()
	if err := <-bound; err != nil {
		t.Fatal(err)
	}
	arch := make(chan error, 1)
	go func() {
		arch <- r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
			_, err := s.Archive(ctx, tx, r.actor(), did("free"))
			return err
		})
	}()
	r.blocked(t)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var ae *apperr.Error
	if err := <-arch; !errors.As(err, &ae) || ae.Code != "workflow_in_use" {
		t.Fatalf("archive after a binding: %v", err)
	}
	if n := r.archivedAndBound(t); n != 0 {
		t.Fatalf("%d bindings reference an archived workflow", n)
	}
}

// Order 2: the archive is written first and not yet committed; the binding waits, then sees archived_at and the trigger refuses it.
func TestArchiveThenBindRefuses(t *testing.T) {
	r := newRig(t)
	s, _ := realService(t)
	release := make(chan struct{})
	archived := make(chan error, 1)
	arch := make(chan error, 1)
	go func() {
		arch <- r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
			if _, err := s.Archive(ctx, tx, r.actor(), did("free")); err != nil {
				archived <- err
				return err
			}
			archived <- nil
			<-release
			return nil
		})
	}()
	if err := <-archived; err != nil {
		t.Fatal(err)
	}
	bind := make(chan error, 1)
	go func() {
		bind <- r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sqlBind, did("ws"), did("t"), did("tb"), did("free"))
			return err
		})
	}()
	r.blocked(t)
	close(release)
	if err := <-arch; err != nil {
		t.Fatal(err)
	}
	if err := <-bind; err == nil || apperr.Wrap(err).Status != 422 {
		t.Fatalf("binding an archived workflow: %v", err)
	}
	if n := r.archivedAndBound(t); n != 0 {
		t.Fatalf("%d bindings reference an archived workflow", n)
	}
}

func TestDefaultWorkflowOfATeamCannotPointAtAnArchivedWorkflow(t *testing.T) {
	r := newRig(t)
	s, _ := realService(t)
	if err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := s.Archive(ctx, tx, r.actor(), did("free"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE teams SET default_workflow_id = $3 WHERE workspace_id = $1 AND id = $2`, did("ws"), did("t"), did("free"))
		return err
	})
	if err == nil || apperr.Wrap(err).Status != 422 {
		t.Fatalf("team default at an archived workflow: %v", err)
	}
}
