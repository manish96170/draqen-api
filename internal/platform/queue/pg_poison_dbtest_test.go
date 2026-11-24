//go:build dbtest

package queue_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// poisonDB fails the payload read of one row id and nothing else (a per-row failure, as against a broken database).
type poisonDB struct {
	db.DB
	id   uuid.UUID
	hits atomic.Int64
}
type poisonTx struct {
	db.Tx
	owner *poisonDB
}

func (p *poisonDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, poisonTx{tx, p}) })
}

// The wrapper must stay a db.Participating so the events Unit can ride on the transaction.
func (p poisonTx) Participant(k any, c func() any) any {
	return p.Tx.(db.Participating).Participant(k, c)
}
func (p poisonTx) BeforeCommit(f func(context.Context) error) {
	p.Tx.(db.Participating).BeforeCommit(f)
}

func (p poisonTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		if strings.Contains(q.SQL, "SELECT workspace_id, kind, payload") && len(q.Arguments) > 0 && q.Arguments[0] == p.owner.id {
			p.owner.hits.Add(1)
			return errBatch{}
		}
	}
	return p.Tx.SendBatch(ctx, b)
}

// Reviewer's TestReview2OnePoisonLoadStarvesHealthyRow, inverted: the healthy lower-priority row is delivered, the poison row is charged
// an attempt with the retry back-off per failed load and is quarantined (dead, last_error load_failed, DLQ event) after max_attempts.
func TestReview2OnePoisonLoadDoesNotStarveHealthyRow(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bad, good, ws := uuid.New(), uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{bad, good} {
		if _, err := admin.Exec(ctx, `INSERT INTO jobs(id,workspace_id,queue,kind,priority,run_at,max_attempts) VALUES($1,$2,'jobs-bulk','test.noop',$3,now()-interval '1 minute',3)`, id, ws, i+1); err != nil {
			t.Fatal(err)
		}
	}
	clk := newClock()
	p := &poisonDB{DB: openDB(t, app, sys), id: bad}
	q := queue.NewPostgresWith(p, clk, queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	var delivered atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { delivered.Add(1); return nil }, queue.SubOpts{})
	}()
	eventually(t, "healthy row delivered despite the poison row", func() bool { return delivered.Load() == 1 && rowOf(t, admin, good.String()).State == "succeeded" })
	if r := rowOf(t, admin, bad.String()); r.State != "queued" || r.Attempts != 1 || r.LastError != "load_failed" {
		t.Fatalf("poison row after one failed load: %+v", r)
	}
	clk.Advance(2 * time.Hour)
	eventually(t, "second charged load", func() bool {
		r := rowOf(t, admin, bad.String())
		return r.Attempts == 2 && r.State == "queued"
	})
	clk.Advance(2 * time.Hour)
	eventually(t, "quarantined after max_attempts", func() bool { return rowOf(t, admin, bad.String()).State == "dead" })
	cancel()
	<-done
	if r := rowOf(t, admin, bad.String()); r.LastError != "load_failed" || p.hits.Load() != 3 || delivered.Load() != 1 {
		t.Fatalf("poison row %+v after %d loads, %d deliveries", r, p.hits.Load(), delivered.Load())
	}
	if outboxCount(t, admin, "system.dlq_message_received") != 1 {
		t.Fatal("quarantine must raise one DLQ event")
	}
}

// A broken database (every load fails with a connection-class error) condemns no row: the claim is handed back with its attempt.
func TestInfrastructureLoadFailureCondemnsNoRow(t *testing.T) {
	admin, app, sys := startPG(t)
	f := &faultDB{DB: openDB(t, app, sys), on: "SELECT workspace_id, kind, payload", err: connFailure}
	q := queue.NewPostgresWith(f, newClock(), queue.PGOpts{IdleBackoff: 30 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("delivered"); return nil }, queue.SubOpts{})
	if f.hits.Load() < 3 || count(t, admin, "state = 'queued' AND attempts = 0") != 1 {
		t.Fatalf("hits %d; the row must stay queued with no attempt charged", f.hits.Load())
	}
}

// The group lock key is injective in (queue, workspace, group): the reviewer's colliding tuples get different keys.
func TestGroupLockKeyIsInjective(t *testing.T) {
	admin, _, _ := startPG(t)
	w1, w2 := uuid.New(), uuid.New()
	key := func(q string, ws *uuid.UUID, g string) (k int64) {
		if err := queue.GroupKey(context.Background(), admin, q, ws, g, &k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	a := key("q", &w1, "x\x1f"+w2.String()+"\x1fy")
	b := key("q\x1f"+w1.String()+"\x1fx", &w2, "y")
	n1, n2 := key("q", nil, "g"), key("q", &uuid.Nil, "g")
	if a == b || n1 == n2 || a == n1 {
		t.Fatalf("lock keys collide: %d %d / %d %d", a, b, n1, n2)
	}
}
