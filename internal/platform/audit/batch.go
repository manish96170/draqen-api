package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// sealBatch is one transaction: lock and check the head, read the oldest unsealed rows, chain them, write the four columns and the new head.
// It returns the rows sealed; a failure of any step leaves the chain exactly as it was (the transaction rolls back).
func (s *Sealer) sealBatch(ctx context.Context, tx db.Tx, ws uuid.UUID, now time.Time) (int, error) {
	h, err := lockHead(ctx, tx, ws, now)
	if err != nil {
		return 0, err
	}
	rows, err := readUnsealed(ctx, tx, ws, s.cfg.BatchSize)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	n := len(rows)
	ids, cts, seqs := make([]uuid.UUID, n), make([]time.Time, n), make([]int64, n)
	prevs, hashes := make([][]byte, n), make([][]byte, n)
	prev, seq := h.hash, h.seq
	for i, r := range rows {
		seq++
		hash, err := r.Hash(prev, seq)
		if err != nil {
			return 0, fmt.Errorf("row %s: %w", r.ID, err)
		}
		ids[i], cts[i], seqs[i], hashes[i] = r.ID, r.CreatedAt, seq, hash
		if seq > 1 {
			prevs[i] = prev
		}
		prev = hash
	}
	tag, err := tx.Exec(ctx, qSealRows, now, ids, cts, seqs, prevs, hashes, ws)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != int64(n) {
		return 0, fmt.Errorf("audit: sealed %d of %d rows", tag.RowsAffected(), n)
	}
	tag, err = tx.Exec(ctx, qHeadSet, ws, seq, prev, now, h.seq)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != 1 {
		return 0, fmt.Errorf("%w: head moved during the batch", ErrHeadMismatch)
	}
	return n, nil
}
