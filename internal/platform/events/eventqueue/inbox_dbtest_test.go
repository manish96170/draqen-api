//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func claim(d db.DB, o db.TxOptions, consumer string, id uuid.UUID, after func() error) (first bool, err error) {
	err = d.WithTx(context.Background(), o, func(ctx context.Context, tx db.Tx) error {
		var e error
		if first, e = events.Inbox(ctx, tx, consumer, id); e != nil {
			return e
		}
		if after != nil {
			return after()
		}
		return nil
	})
	return first, err
}

// 16 connections claim the same (consumer, event): exactly one is first, however they interleave; another consumer or event is independent.
func TestInboxClaimIsIdempotentUnderConcurrency(t *testing.T) {
	e := startPG(t)
	d, ws, id := e.open(t), uuid.New(), uuid.New()
	var firsts atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f, err := claim(d, db.TxOptions{Workspace: ws}, "c1", id, nil); err != nil {
				t.Error(err)
			} else if f {
				firsts.Add(1)
			}
		}()
	}
	wg.Wait()
	if firsts.Load() != 1 || scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox WHERE consumer = 'c1' AND event_id = $1 AND workspace_id = $2", id, ws) != 1 {
		t.Fatalf("%d first claims", firsts.Load())
	}
	if f, _ := claim(d, db.TxOptions{Workspace: ws}, "c2", id, nil); !f {
		t.Fatal("a second consumer must have its own claim")
	}
	if f, _ := claim(d, db.TxOptions{System: true}, "c1", uuid.New(), nil); !f {
		t.Fatal("an instance claim (system role, NULL workspace) must work")
	}
}

// A crash between the claim and the handler (a rollback) leaves no claim, so the redelivery is first again.
func TestInboxClaimRollsBackWithTheHandler(t *testing.T) {
	e := startPG(t)
	d, ws, id := e.open(t), uuid.New(), uuid.New()
	if _, err := claim(d, db.TxOptions{Workspace: ws}, "c", id, func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox") != 0 {
		t.Fatal("claim survived a rollback")
	}
	if f, err := claim(d, db.TxOptions{Workspace: ws}, "c", id, nil); err != nil || !f {
		t.Fatalf("redelivery first=%v err=%v", f, err)
	}
}

func TestInboxRefusesNonReadCommitted(t *testing.T) {
	e := startPG(t)
	err := e.open(t).WithTx(context.Background(), db.TxOptions{Workspace: uuid.New(), Isolation: pgx.RepeatableRead}, func(ctx context.Context, tx db.Tx) error {
		_, err := events.Inbox(ctx, tx, "c", uuid.New())
		return err
	})
	if !errors.Is(err, events.ErrInboxIsolation) {
		t.Fatalf("got %v", err)
	}
}
