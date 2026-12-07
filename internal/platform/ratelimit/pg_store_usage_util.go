package ratelimit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func sortedUsage(rows map[pgUsageKey]UsageRow) []pgUsageKey {
	ks := make([]pgUsageKey, 0, len(rows))
	for k := range rows {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return fmt.Sprint(ks[i]) < fmt.Sprint(ks[j]) })
	return ks
}

func hashUsage(rows map[pgUsageKey]UsageRow) []byte {
	h := sha256.New()
	for _, k := range sortedUsage(rows) {
		r := rows[k]
		_, _ = fmt.Fprintf(h, "%v|%d|%d|%d|%d|%d|%v\n", k, r.Requests, r.Cost, r.MaxCost, r.Throttled, r.Errors, r.UserID)
	}
	return h.Sum(nil)
}

func scanOne(ctx context.Context, tx db.Querier, sql string, args []any, dest ...any) error {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := tx.SendBatch(ctx, b)
	err := br.QueryRow().Scan(dest...)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return err
}

// claimUsage records the receipt of the batch; done means it was recorded before with the same rows (a replay).
func claimUsage(ctx context.Context, tx db.Querier, ws uuid.UUID, batch string, rows map[pgUsageKey]UsageRow) (bool, error) {
	h := hashUsage(rows)
	var stored []byte
	err := scanOne(ctx, tx, `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, state, applied, expires_at)
 VALUES ($1, 'system', $2, $3, $4, 'completed', true, now() + make_interval(days => $5)) ON CONFLICT DO NOTHING RETURNING request_hash`,
		[]any{ws, usageScope, batch, h, receiptDays}, &stored)
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var same bool
	if err := scanOne(ctx, tx, `SELECT request_hash = $4 FROM idempotency_keys WHERE workspace_id = $1 AND credential_ref = 'system' AND scope = $2 AND key = $3`,
		[]any{ws, usageScope, batch, h}, &same); err != nil {
		return false, err
	}
	if !same {
		return false, invalid("a batch id was reused with different usage rows")
	}
	return true, nil
}

func upsertUsage(ctx context.Context, tx db.Querier, ws uuid.UUID, rows map[pgUsageKey]UsageRow) error {
	b := &pgx.Batch{}
	for _, k := range sortedUsage(rows) {
		r := rows[k]
		var user any
		if r.UserID != uuid.Nil {
			user = r.UserID
		}
		b.Queue(usageUpsertSQL, ws, k.hour, k.kind, k.cred, user, k.endpoint, int32(r.Requests), r.Cost, int32(r.MaxCost), int32(r.Throttled), int32(r.Errors)) //nolint:gosec // G115: counters of one flush stay far below 2^31; the column is int4
	}
	br := tx.SendBatch(ctx, b)
	for range rows {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return err
		}
	}
	return br.Close()
}

// countStaleUsage counts the rows of stale batches that have no receipt (applied ones are not a loss).
func (s *PgStore) countStaleUsage(ctx context.Context, stale map[[2]string]int) (lost int, err error) {
	for g, n := range stale {
		ws := uuid.MustParse(g[0])
		var applied bool
		err := s.d.WithTx(db.WithoutTxFence(ctx), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			return scanOne(ctx, tx, `SELECT EXISTS (SELECT 1 FROM idempotency_keys WHERE workspace_id = $1 AND credential_ref = 'system' AND scope = $2 AND key = $3)`,
				[]any{ws, usageScope, g[1]}, &applied)
		})
		if err != nil {
			return 0, err
		}
		if !applied {
			lost += n
		}
	}
	return lost, nil
}
