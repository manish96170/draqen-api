//go:build dbtest

package queue_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

const groupInsert = `INSERT INTO jobs (id, workspace_id, queue, kind, group_key, run_at) VALUES ($1, $2, 'jobs-bulk', 'test.noop', 'group', now() - interval '1 minute')`

// holdClaim claims in a transaction that stays open until release is closed.
func holdClaim(ctx context.Context, d db.DB, q *queue.PG, claimed chan<- uuid.UUID, release <-chan struct{}) <-chan error {
	finished := make(chan error, 1)
	go func() {
		finished <- d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
			id, ok, err := q.ClaimInTx(ctx, tx, "jobs-bulk")
			if err != nil || !ok {
				return fmt.Errorf("claim: ok=%v err=%v", ok, err)
			}
			claimed <- id
			<-release
			return nil
		})
	}()
	return finished
}

// The review B01 interleaving, made deterministic: a later row is claimed in a transaction that stays open, the earlier row commits,
// and a real worker must not take it before the first claim commits.
func TestGroupEarlierEnqueueCommitsDuringOpenClaim(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx := context.Background()
	d := openDB(t, app, sys)
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	producer, err := pgx.Connect(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close(ctx)
	prodtx, err := producer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer prodtx.Rollback(ctx)
	ws, earlier, later := uuid.New(), uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("00000000-0000-7000-8000-000000000002")
	if _, err = prodtx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil {
		t.Fatal(err)
	}
	if _, err = prodtx.Exec(ctx, groupInsert, earlier, ws); err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(ctx, groupInsert, later, ws); err != nil {
		t.Fatal(err)
	}
	claimed, release := make(chan uuid.UUID, 1), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	finished := holdClaim(ctx, d, q, claimed, release)
	if id := <-claimed; id != later {
		t.Fatalf("first claim took %s, want the later row", id)
	}
	if err = prodtx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var ran sync.Map
	subDone := make(chan struct{})
	go func() {
		defer close(subDone)
		_ = q.Subscribe(cctx, "jobs-bulk", func(_ context.Context, dl queue.Delivery) error { ran.Store(dl.ID, true); return nil }, queue.SubOpts{})
	}()
	time.Sleep(500 * time.Millisecond)
	ran.Range(func(k, _ any) bool { t.Errorf("a worker ran %v while the first claim was uncommitted", k); return true })
	if n := count(t, admin, "state = 'running' AND group_key = 'group'"); n > 1 {
		t.Fatalf("group has %d simultaneous running rows", n)
	}
	once.Do(func() { close(release) })
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(ctx, `UPDATE jobs SET state = 'succeeded', locked_by = NULL, locked_until = NULL WHERE id = $1`, later); err != nil {
		t.Fatal(err)
	}
	eventually(t, "earlier row runs after the later one finished", func() bool { return count(t, admin, "state = 'succeeded'") == 2 })
	cancel()
	<-subDone
}
