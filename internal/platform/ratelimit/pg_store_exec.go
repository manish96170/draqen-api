package ratelimit

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Statements go through batches, the sanctioned sink of platform code (rawsqllint sql-sink).
type stmtKind int

const (
	kRead stmtKind = iota
	kMerge
)

type pgStmt struct {
	kind stmtKind
	args []any
}

// queue is the one place a statement enters a batch; its SQL always comes from a constant at the call site (neonlint).
func queue(b *pgx.Batch, sql string, args ...any) { b.Queue(sql, args...) }

func queueKind(b *pgx.Batch, s pgStmt) {
	if s.kind == kRead {
		queue(b, readSQL, s.args...)
		return
	}
	queue(b, mergeSQL, s.args...)
}

type pgRes struct {
	level float64
	at    time.Time
	ok    bool // a row came back (a read of an absent bucket returns none)
}

// lockAndClaim is one round trip: the advisory locks in ascending order, then the receipt claim. The result names the receipts that are new.
func lockAndClaim(ctx context.Context, tx db.Tx, ids []int64, claims []uuid.UUID) (map[uuid.UUID]bool, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	fresh := map[uuid.UUID]bool{}
	if len(ids)+len(claims) == 0 {
		return fresh, nil
	}
	b := &pgx.Batch{}
	for _, id := range ids {
		queue(b, `SELECT pg_advisory_xact_lock($1::bigint)`, id)
	}
	if len(claims) > 0 {
		queue(b, claimSQL, claims)
	}
	br := tx.SendBatch(ctx, b)
	for range ids {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return nil, err
		}
	}
	if len(claims) > 0 {
		if err := scanIDs(br, fresh); err != nil {
			_ = br.Close()
			return nil, err
		}
	}
	return fresh, br.Close()
}

func scanIDs(br pgx.BatchResults, into map[uuid.UUID]bool) error {
	rows, err := br.Query()
	for err == nil && rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err == nil {
			into[id] = true
		}
	}
	if err == nil {
		err = rows.Err()
	}
	return err
}

// receiptsPresent names the receipts that exist (a read: no lock, no insert).
func receiptsPresent(ctx context.Context, tx db.Tx, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	have := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return have, nil
	}
	b := &pgx.Batch{}
	queue(b, haveSQL, ids)
	br := tx.SendBatch(ctx, b)
	if err := scanIDs(br, have); err != nil {
		_ = br.Close()
		return nil, err
	}
	return have, br.Close()
}

func queryAll(ctx context.Context, tx db.Tx, stmts []pgStmt) ([]pgRes, error) {
	out := make([]pgRes, len(stmts))
	if len(stmts) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, s := range stmts {
		queueKind(b, s)
	}
	br := tx.SendBatch(ctx, b)
	for i := range stmts {
		err := br.QueryRow().Scan(&out[i].level, &out[i].at)
		switch {
		case err == nil:
			out[i].ok = true
		case !errors.Is(err, pgx.ErrNoRows):
			_ = br.Close()
			return nil, err
		}
	}
	return out, br.Close()
}

const (
	readSQL  = `SELECT bucket_level, read_at FROM ops.limiter_read_bucket($1::uuid, $2::text, $3::text, $4::text)`
	mergeSQL = `SELECT bucket_level, merged_at FROM ops.limiter_merge_bucket($1::uuid, $2::text, $3::text, $4::text, $5::float8, $6::float8, $7::float8)`
)

func mergeArgs(d Delta) []any {
	return append(d.Key.sqlKey(), d.Cost, d.Capacity, d.Capacity/3600)
}
