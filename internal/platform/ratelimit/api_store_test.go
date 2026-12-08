package ratelimit

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// noSQL is a querier that fails the test when it is used: every refusal below must happen before any statement is sent.
type noSQL struct{ t *testing.T }

func (q noSQL) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	q.t.Fatal("SQL sent")
	return pgconn.CommandTag{}, nil
}
func (q noSQL) Query(context.Context, string, ...any) (pgx.Rows, error) {
	q.t.Fatal("SQL sent")
	return nil, nil
}
func (q noSQL) QueryRow(context.Context, string, ...any) pgx.Row { q.t.Fatal("SQL sent"); return nil }
func (q noSQL) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults {
	q.t.Fatal("SQL sent")
	return nil
}
func (q noSQL) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	q.t.Fatal("SQL sent")
	return 0, nil
}

func txCtx(t *testing.T, ws uuid.UUID, writes bool) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Writes: writes, Q: noSQL{t}, Simulated: true})
}

func TestAPIStoreRefusesBeforeAnySQL(t *testing.T) {
	s := NewAPIStore()
	good := Delta{Key: BucketKey{wsA, "user", "u", "requests"}, Cost: 1, Capacity: 10}
	withBatch := func(d Delta, b string) Delta { d.Batch = b; return d }
	other := good
	other.Key.Workspace = wsB
	huge := make([]Delta, MaxTxItems+1)
	for i := range huge {
		huge[i] = good
	}
	for name, c := range map[string]struct {
		ctx context.Context
		ds  []Delta
		is  error
	}{
		"no transaction":         {context.Background(), []Delta{good}, ErrOutsideTx},
		"read-only transaction":  {txCtx(t, wsA, false), []Delta{good}, ErrOutsideTx},
		"no workspace":           {txCtx(t, uuid.Nil, true), []Delta{good}, ErrOutsideTx},
		"foreign workspace":      {txCtx(t, wsA, true), []Delta{other}, ErrInvalid},
		"mixed workspaces":       {txCtx(t, wsA, true), []Delta{good, other}, ErrInvalid},
		"global bucket":          {txCtx(t, wsA, true), []Delta{{Key: BucketKey{uuid.Nil, "user", "u", "requests"}, Capacity: 10}}, ErrInvalid},
		"batch not a UUIDv7":     {txCtx(t, wsA, true), []Delta{withBatch(good, "b1")}, ErrInvalid},
		"two batches":            {txCtx(t, wsA, true), []Delta{withBatch(good, ids.New().String()), withBatch(good, ids.New().String())}, ErrInvalid},
		"NaN cost":               {txCtx(t, wsA, true), []Delta{{Key: good.Key, Cost: math.NaN(), Capacity: 10}}, ErrInvalid},
		"more than MaxTxItems":   {txCtx(t, wsA, true), huge, ErrInvalid},
		"cancelled context":      {cancelled(txCtx(t, wsA, true)), []Delta{good}, context.Canceled},
		"unknown subject kind":   {txCtx(t, wsA, true), []Delta{{Key: BucketKey{wsA, "nope", "u", "d"}, Capacity: 1}}, ErrInvalid},
		"id over the SQL bound":  {txCtx(t, wsA, true), []Delta{{Key: BucketKey{wsA, "user", strings.Repeat("x", 300), "d"}, Capacity: 1}}, ErrInvalid},
		"capacity out of range":  {txCtx(t, wsA, true), []Delta{{Key: good.Key, Cost: 1, Capacity: 0}}, ErrInvalid},
		"batch of another shape": {txCtx(t, wsA, true), []Delta{withBatch(good, strings.Repeat("a", 300))}, ErrInvalid},
	} {
		if _, err := s.MergeTx(c.ctx, c.ds); !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
	}
}

func cancelled(ctx context.Context) context.Context {
	c, cancel := context.WithCancel(ctx)
	cancel()
	return c
}

func TestAPIStoreUsageRefusesBeforeAnySQL(t *testing.T) {
	s := NewAPIStore()
	row := UsageRow{Workspace: wsA, Hour: t0, CredKind: "api_key", CredID: userU, Endpoint: "GET /x", Requests: 1}
	foreign, neg, mixed := row, row, row
	foreign.Workspace, neg.Requests, mixed.Batch = wsB, -1, ids.New().String()
	bad := row
	bad.Batch = "not-a-uuid"
	for name, c := range map[string]struct {
		ctx  context.Context
		rows []UsageRow
		is   error
	}{
		"no transaction":     {context.Background(), []UsageRow{row}, ErrOutsideTx},
		"read-only":          {txCtx(t, wsA, false), []UsageRow{row}, ErrOutsideTx},
		"foreign workspace":  {txCtx(t, wsA, true), []UsageRow{foreign}, ErrInvalid},
		"mixed workspaces":   {txCtx(t, wsA, true), []UsageRow{row, foreign}, ErrInvalid},
		"mixed batches":      {txCtx(t, wsA, true), []UsageRow{row, mixed}, ErrInvalid},
		"negative value":     {txCtx(t, wsA, true), []UsageRow{neg}, ErrInvalid},
		"batch not a UUIDv7": {txCtx(t, wsA, true), []UsageRow{bad}, ErrInvalid},
	} {
		if err := s.AddUsageTx(c.ctx, c.rows); !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
	}
	if err := s.AddUsageTx(context.Background(), nil); err != nil {
		t.Errorf("no rows is a no-op: %v", err)
	}
}
