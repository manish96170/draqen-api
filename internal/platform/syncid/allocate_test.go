package syncid

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type tx struct {
	db.Tx
	sql  string
	args []any
	val  int64
	err  error
}

func (t *tx) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	t.sql, t.args = b.QueuedQueries[0].SQL, b.QueuedQueries[0].Arguments
	return &res{t}
}

type res struct{ t *tx }

func (r *res) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (r *res) Query() (pgx.Rows, error)         { return nil, nil }
func (r *res) QueryRow() pgx.Row                { return r }
func (r *res) Close() error                     { return nil }
func (r *res) Tx() pgx.Tx                       { return nil }
func (r *res) Scan(d ...any) error {
	if r.t.err != nil {
		return r.t.err
	}
	*(d[0].(*int64)) = r.t.val
	return nil
}

func TestNextSyncID(t *testing.T) {
	x := &tx{val: 12}
	got, err := NextSyncID(context.Background(), x, 3)
	if err != nil || got != 12 || x.args[0] != 3 || !strings.Contains(x.sql, "ops.next_sync_id") {
		t.Fatalf("%d %v %q %v", got, err, x.sql, x.args)
	}
	if strings.Contains(x.sql, "workspace") {
		t.Fatal("the workspace is never passed (06 9.5)")
	}
}

func TestNextSyncIDRefusals(t *testing.T) {
	for _, n := range []int{0, -1, MaxRange + 1} {
		if _, err := NextSyncID(context.Background(), &tx{val: 9}, n); !errors.Is(err, ErrBadCount) {
			t.Errorf("n=%d: %v", n, err)
		}
	}
	if _, err := NextSyncID(context.Background(), nil, 1); !errors.Is(err, ErrNoTx) {
		t.Fatal("nil tx accepted")
	}
	if _, err := NextSyncID(context.Background(), &tx{val: 2}, 5); err == nil {
		t.Fatal("a counter below the range size must be refused")
	}
	boom := errors.New("secret-detail")
	_, err := NextSyncID(context.Background(), &tx{err: boom}, 1)
	if !errors.Is(err, boom) || strings.Contains(err.Error(), "secret-detail") {
		t.Fatalf("%v", err)
	}
}
