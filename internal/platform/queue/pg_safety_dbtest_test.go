//go:build dbtest

package queue_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// A payload and a handler error that carry a marker secret never reach a log line, a metric dimension, a life event or last_error.
func TestPayloadMarkerNeverLeaks(t *testing.T) {
	const marker = "MARKER-SECRET-7c1f"
	admin, app, sys := startPG(t)
	var logs syncBuf
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	m := &rec{}
	var mu sync.Mutex
	var lives []queue.Life
	cfg := queue.PGConfig{Metrics: m, ReapEvery: -1, OnLife: func(_ context.Context, _ db.Tx, l queue.Life) error {
		mu.Lock()
		lives = append(lives, l)
		mu.Unlock()
		return nil
	}}
	d := openDB(t, app, sys)
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, cfg)
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{"email":"`+marker+`"}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, dl queue.Delivery) error {
		return fmt.Errorf("cannot mail %s", dl.Payload)
	}, queue.SubOpts{})
	eventually(t, "first failure", func() bool { return count(t, admin, "attempts = 1 AND state = 'queued'") == 1 })
	cancel()
	time.Sleep(100 * time.Millisecond)
	var lastErr string
	_ = admin.QueryRow(context.Background(), `SELECT coalesce(last_error, '') FROM jobs WHERE payload::text LIKE '%'||$1||'%'`, marker).Scan(&lastErr)
	mu.Lock()
	all := fmt.Sprint(lives) + fmt.Sprint(m.dims) + logs.String() + lastErr
	mu.Unlock()
	if strings.Contains(all, marker) {
		t.Fatalf("marker secret leaked into logs, metrics, life events or last_error: %q", all)
	}
	if lastErr == "" || strings.Contains(lastErr, "cannot mail") {
		t.Fatalf("last_error should hold a type name only, got %q", lastErr)
	}
}

func TestSubscribeLeavesNoGoroutines(t *testing.T) {
	_, app, sys := startPG(t)
	d := openDB(t, app, sys)
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: 10 * time.Millisecond})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	base := runtime.NumGoroutine()
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		if err := q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{Concurrency: 8}); err != nil {
			t.Fatal(err)
		}
		cancel()
	}
	eventually(t, "goroutines back to baseline", func() bool { return runtime.NumGoroutine() <= base+2 })
}

func TestPublishRefusals(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	q := queue.NewPostgres(d, newClock(), queue.PGOpts{})
	ctx, ws := context.Background(), uuid.New()
	big := msg("jobs-bulk", "test.noop", ws, `{"x":"`+strings.Repeat("a", queue.MaxPayload)+`"}`)
	for name, m := range map[string]queue.Message{"no queue": msg("", "test.noop", ws, `{}`), "no kind": msg("jobs-bulk", "", ws, `{}`), "too big": big,
		"unknown kind": msg("jobs-bulk", "no.such", ws, `{}`)} {
		if err := q.Publish(ctx, m); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	dup := msg("jobs-bulk", "test.noop", ws, `{}`)
	dup.DedupeKey = "k1"
	for i := 0; i < 3; i++ {
		if err := q.Publish(ctx, dup); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, admin, "idempotency_key = 'k1'"); n != 1 {
		t.Fatalf("dedupe left %d rows", n)
	}
	// Inside a relay transaction the rows join it: a rollback leaves nothing, a foreign workspace is refused.
	boom := errors.New("rollback")
	err := d.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		if err := q.Publish(ctx, msg("jobs-bulk", "test.noop", ws, `{"rolled":"back"}`)); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || count(t, admin, "payload ? 'rolled'") != 0 {
		t.Fatalf("rolled-back publish left a row (err %v)", err)
	}
	err = d.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		return q.Publish(ctx, msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	})
	if !errors.Is(err, queue.ErrBadMessage) {
		t.Fatalf("foreign workspace in a tenant tx: %v", err)
	}
}
