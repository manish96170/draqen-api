//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func contiguous(t *testing.T, e *env, ws uuid.UUID, n int64) {
	t.Helper()
	if got := e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND workspace_seq IS NOT NULL`, ws); got != n {
		t.Fatalf("%d sealed rows, want %d", got, n)
	}
	if got := e.count(t, `SELECT count(DISTINCT workspace_seq) FILTER (WHERE workspace_seq BETWEEN 1 AND $2) FROM audit_log WHERE workspace_id=$1`, ws, n); got != n {
		t.Fatalf("%d distinct sequence numbers in 1..%d", got, n)
	}
}

// Several sealers race on one workspace: every row gets exactly one sequence number, 1..n with no gap and no duplicate, and the chain verifies.
func TestParallelSealersOneWorkspace(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 300, 3)
	var wg sync.WaitGroup
	for range 4 {
		s := e.sealer(t, 7, clock.System())
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if _, _, err := s.SealWorkspace(context.Background(), ws); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	contiguous(t, e, ws, 300)
	verifyOK(t, e, ws, audit.Verifier{CheckHead: true})
}

// The head row lock is what serialises sealers (a deterministic proof, not a race): while it is held the sealer of that workspace waits, a sealer
// of another workspace does not, and the first finishes after the release.
func TestHeadLockSerialisesSealersPerWorkspace(t *testing.T) {
	e := sharedEnv(t)
	ws, other := chain(t, e, 2), chain(t, e, 2)
	e.seed(t, ws, 1, 1)
	e.seed(t, other, 1, 1)
	ctx := context.Background()
	tx, err := e.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM audit_chain_heads WHERE workspace_id = $1 FOR UPDATE`, ws); err != nil {
		t.Fatal(err)
	}
	s := e.sealer(t, 0, clock.System())
	done := make(chan error, 1)
	go func() { _, _, err := s.SealWorkspace(ctx, ws); done <- err }()
	if _, _, err := s.SealWorkspace(ctx, other); err != nil {
		t.Fatalf("another workspace must not wait: %v", err)
	}
	select {
	case err := <-done:
		t.Fatalf("the sealer ran while the head was locked: %v", err)
	case <-time.After(800 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	contiguous(t, e, ws, 3)
}

// A row with no canonical form (a float in metadata, planted by the owner) makes the batch fail as a whole: no row is sealed, the head stays, and
// after the row is removed the same rows seal.
func TestBatchIsAllOrNothing(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 4, 2)
	e.attack(t, `INSERT INTO audit_log (id, created_at, workspace_id, payload_hash, actor_type, action, category, metadata) VALUES ('00000000-0000-0000-0000-00000000dead', now(), $1, decode('00', 'hex'), 'system', 'x', 'config', '{"v":1.5}')`, ws)
	s := e.sealer(t, 0, clock.System())
	rows, _, err := s.SealWorkspace(context.Background(), ws)
	if !errors.Is(err, audit.ErrNotCanonical) || rows != 0 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
	if e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, ws) != 0 || e.count(t, `SELECT coalesce(max(last_seq), 0) FROM audit_chain_heads WHERE workspace_id=$1`, ws) != 0 {
		t.Fatal("a failed batch left a partial seal")
	}
	e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1 AND id = '00000000-0000-0000-0000-00000000dead'`, ws)
	if rows, _, err := s.SealWorkspace(context.Background(), ws); err != nil || rows != 4 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
	verifyOK(t, e, ws, audit.Verifier{CheckHead: true})
}

// The default batch is the 5,000 of the spec: 5,001 rows take two batches.
func TestDefaultBatchIs5000(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 5001, 5001)
	rows, batches, err := e.sealer(t, 0, clock.System()).SealWorkspace(context.Background(), ws)
	if err != nil || rows != 5001 || batches != 2 {
		t.Fatalf("rows=%d batches=%d err=%v", rows, batches, err)
	}
	if rep := verifyOK(t, e, ws, audit.Verifier{CheckHead: true}); rep.RowsChecked != 5001 {
		t.Fatalf("%+v", rep)
	}
}

// Run takes every workspace with unsealed rows (oldest first, bounded), reports the failing one and still seals the others.
func TestRunSealsEveryWorkspaceAndReportsFailures(t *testing.T) {
	e := start(t)
	t.Cleanup(func() { _ = e.cleanup() })
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	for _, ws := range []uuid.UUID{a, b, c} {
		e.seed(t, ws, 3, 1)
	}
	e.attack(t, `UPDATE audit_log SET metadata = '{"v":1.5}' WHERE workspace_id = $1`, b)
	var failed []uuid.UUID
	s, err := audit.NewSealer(e.openDB(t), audit.Config{WorkspaceError: func(ws uuid.UUID, _ error) { failed = append(failed, ws) }})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Run(context.Background())
	if !errors.Is(err, audit.ErrNotCanonical) || res.Workspaces != 3 || res.Failed != 1 || res.Rows != 6 || len(failed) != 1 || failed[0] != b {
		t.Fatalf("%+v %v %v", res, err, failed)
	}
	contiguous(t, e, a, 3)
	contiguous(t, e, c, 3)
	contiguous(t, e, b, 0)
}
