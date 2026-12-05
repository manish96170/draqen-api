package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var errInsert = errors.New("insert reached the transaction")

// failQ is a Querier that records that the insert reached it.
type failQ struct{ db.Querier }

func (failQ) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return failBatch{} }

type failBatch struct{ pgx.BatchResults }

func (failBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errInsert }
func (failBatch) Close() error                     { return nil }

var msg = queue.Message{Queue: "jobs", Kind: "k"}

func TestAPIQueueFailsFastOutsideATransactionAndPublishesInsideOne(t *testing.T) {
	a, err := BuildWith(context.Background(), fullOptions(apiEnv()), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if _, ok := a.Queue.(txOnlyQueue); !ok {
		t.Fatalf("api queue is %T", a.Queue)
	}
	if err := a.Queue.Publish(context.Background(), msg); !errors.Is(err, ErrPublishOutsideTx) {
		t.Errorf("Publish outside a transaction = %v", err)
	}
	if err := a.Queue.Subscribe(context.Background(), "jobs", nil, queue.SubOpts{}); !errors.Is(err, ErrNoSubscribe) {
		t.Errorf("Subscribe = %v", err)
	}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Q: failQ{}})
	if err := a.Queue.Publish(ctx, msg); !errors.Is(err, errInsert) {
		t.Errorf("Publish inside a transaction must insert through the caller's Querier: %v", err)
	}
}

// The reason for the wrapper: the plain Postgres queue of an api DB fails at the first publish outside a transaction.
func TestPlainPGQueueOnAnAPIDBFailsAtRuntime(t *testing.T) {
	st, err := LoadFrom(apiEnv(), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), st.DB, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	err = queue.NewPostgres(d, clock.System(), queue.PGOpts{}).Publish(context.Background(), msg)
	if !errors.Is(err, db.ErrNoSystemPool) {
		t.Fatalf("Publish = %v, want db.ErrNoSystemPool", err)
	}
}

func TestWorkerKeepsThePlainPostgresQueue(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "postgres")
	o := fullOptions(l)
	o.LimiterStore = nil
	a, err := BuildWith(context.Background(), o, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if _, ok := a.Queue.(txOnlyQueue); ok {
		t.Error("worker must get the full queue")
	}
}
