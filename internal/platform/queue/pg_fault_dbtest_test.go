//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var errInjected = errors.New("injected read failure")

// faultDB fails every statement whose text contains on, in any transaction it opens (a read error injected into the claim or the load).
type faultDB struct {
	db.DB
	on   string
	hits atomic.Int64
}

type errRow struct{ err error }

func (e errRow) Scan(...any) error { return e.err }

type faultTx struct {
	db.Tx
	f *faultDB
}

func (f *faultDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return f.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, faultTx{tx, f}) })
}

func (t faultTx) hit(sql string) bool {
	if strings.Contains(sql, t.f.on) {
		t.f.hits.Add(1)
		return true
	}
	return false
}

type errBatch struct{ pgx.BatchResults }

func (errBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errInjected }
func (errBatch) Query() (pgx.Rows, error)         { return nil, errInjected }
func (errBatch) QueryRow() pgx.Row                { return errRow{errInjected} }
func (errBatch) Close() error                     { return nil }

func (t faultTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, it := range b.QueuedQueries {
		if t.hit(it.SQL) {
			return errBatch{}
		}
	}
	return t.Tx.SendBatch(ctx, b)
}

func (t faultTx) QueryRow(ctx context.Context, sql string, a ...any) pgx.Row {
	if t.hit(sql) {
		return errRow{errInjected}
	}
	return t.Tx.QueryRow(ctx, sql, a...)
}

func (t faultTx) Query(ctx context.Context, sql string, a ...any) (pgx.Rows, error) {
	if t.hit(sql) {
		return nil, errInjected
	}
	return t.Tx.Query(ctx, sql, a...)
}

func (t faultTx) Exec(ctx context.Context, sql string, a ...any) (pgconn.CommandTag, error) {
	if t.hit(sql) {
		return pgconn.CommandTag{}, errInjected
	}
	return t.Tx.Exec(ctx, sql, a...)
}

// A read error in the claim statement or in the payload load never claims or delivers: the row stays queued, with its attempt returned.
func TestReadErrorsNeverClaimAndNeverLookEmpty(t *testing.T) {
	admin, app, sys := startPG(t)
	base := openDB(t, app, sys)
	for _, on := range []string{"FOR UPDATE SKIP LOCKED", "SELECT workspace_id, kind, payload"} {
		m := &rec{}
		f := &faultDB{DB: base, on: on}
		q := queue.NewPostgresWith(f, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Metrics: m, ReapEvery: -1})
		if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
			t.Fatal(err)
		}
		var called atomic.Int64
		ctx, cancel := context.WithCancel(context.Background())
		go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { called.Add(1); return nil }, queue.SubOpts{})
		eventually(t, "claim errors counted for "+on, func() bool { return m.get("queue_claim_errors_total") >= 3 })
		cancel()
		time.Sleep(50 * time.Millisecond)
		if called.Load() != 0 || count(t, admin, "state <> 'queued' OR attempts <> 0") != 0 {
			t.Fatalf("%s: handler called %d times or row left claimed", on, called.Load())
		}
		if f.hits.Load() == 0 {
			t.Fatalf("%s: fault never hit (test would pass vacuously)", on)
		}
		admin.Exec(context.Background(), `DELETE FROM jobs`)
	}
}

func TestFairnessReadErrorClaimsNothing(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	m := &rec{}
	skip := func(context.Context, string) ([]uuid.UUID, error) { return nil, errInjected }
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Metrics: m, Skip: skip, ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("delivered"); return nil }, queue.SubOpts{})
	eventually(t, "errors counted", func() bool { return m.get("queue_claim_errors_total") >= 2 })
	cancel()
	if count(t, admin, "state <> 'queued'") != 0 {
		t.Fatal("row claimed on a fairness read error")
	}
}

func TestFairnessSkipsWorkspace(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	noisy, quiet := uuid.New(), uuid.New()
	skip := func(context.Context, string) ([]uuid.UUID, error) { return []uuid.UUID{noisy}, nil }
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Skip: skip, ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", noisy, `{}`), msg("jobs-bulk", "test.noop", quiet, `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
	eventually(t, "quiet job done", func() bool { return count(t, admin, "state = 'succeeded'") == 1 })
	time.Sleep(100 * time.Millisecond)
	if count(t, admin, "state = 'queued' AND workspace_id = '"+noisy.String()+"'") != 1 {
		t.Fatal("skipped workspace was claimed")
	}
}

// A persistent load failure must back off like a claim failure, not re-claim the same row in a tight loop (review M03).
func TestLoadFailureBacksOff(t *testing.T) {
	_, app, sys := startPG(t)
	f := &faultDB{DB: openDB(t, app, sys), on: "SELECT workspace_id, kind, payload"}
	q := queue.NewPostgresWith(f, newClock(), queue.PGOpts{IdleBackoff: 100 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
	}()
	time.Sleep(time.Second)
	cancel()
	<-done
	if n := f.hits.Load(); n > 15 {
		t.Fatalf("load retried %d times in 1 s with a 100 ms back-off", n)
	}
}
