package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrHeadMismatch: audit_chain_heads disagrees with the sealed rows of audit_log (the head was edited, rolled back or deleted, or a sealed
// row was removed or forked). The sealer refuses to extend a chain it cannot tie to its head; it never repairs one.
var ErrHeadMismatch = errors.New("audit: chain head does not match the sealed rows")

type head struct {
	seq  int64
	hash []byte
}

// lockHead creates the head at genesis when the workspace has none, locks it FOR UPDATE (this is the one lock that serialises two sealers or a
// sealer and an anchor writer on a workspace) and ties it to the rows: max(workspace_seq) must equal the head and the row at it must carry the
// head's hash. When retention removed every sealed row, the head must equal a written anchor.
func lockHead(ctx context.Context, q db.Querier, ws uuid.UUID, now time.Time) (head, error) {
	if _, err := q.Exec(ctx, qHeadInit, ws, Genesis(ws), now); err != nil {
		return head{}, err
	}
	var h head
	if err := q.QueryRow(ctx, qHeadLock, ws).Scan(&h.seq, &h.hash); err != nil {
		return head{}, err
	}
	return h, checkTail(ctx, q, ws, h)
}

// stableHead is the anchor writer's read of the head. It takes no row lock (the head is audit-class, and anchor rows are written first in the lock
// order of data-model 02 3.1: an anchor writer must never hold the head and then write a domain row). It reads the head, ties it to the rows,
// reads the head again and retries when the sealer moved it in between; the sealer changes head and rows in one transaction and the sequence only
// grows, so two equal reads around the tie-check mean the check saw one committed state. ok is false when the workspace has no head yet.
func stableHead(ctx context.Context, q db.Querier, ws uuid.UUID) (h head, ok bool, err error) {
	for range 5 {
		first, found, err := readHead(ctx, q, ws)
		if err != nil || !found {
			return head{}, false, err
		}
		if err := checkTail(ctx, q, ws, first); err != nil {
			again, _, e2 := readHead(ctx, q, ws)
			if e2 != nil {
				return head{}, false, e2
			}
			if again.seq != first.seq || !bytes.Equal(again.hash, first.hash) {
				continue
			}
			return head{}, false, err
		}
		again, _, err := readHead(ctx, q, ws)
		if err != nil {
			return head{}, false, err
		}
		if again.seq == first.seq && bytes.Equal(again.hash, first.hash) {
			return first, true, nil
		}
	}
	return head{}, false, fmt.Errorf("%w: the head kept moving", ErrHeadMismatch)
}

func readHead(ctx context.Context, q db.Querier, ws uuid.UUID) (h head, found bool, err error) {
	err = q.QueryRow(ctx, qHeadRead, ws).Scan(&h.seq, &h.hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return head{}, false, nil
	}
	return h, err == nil, err
}

func checkTail(ctx context.Context, q db.Querier, ws uuid.UUID, h head) error {
	var top *int64
	if err := q.QueryRow(ctx, qMaxSeq, ws).Scan(&top); err != nil {
		return err
	}
	switch {
	case top == nil && h.seq == 0:
		if !bytes.Equal(h.hash, Genesis(ws)) {
			return fmt.Errorf("%w: genesis head with a foreign hash", ErrHeadMismatch)
		}
		return nil
	case top == nil:
		var n int
		if err := q.QueryRow(ctx, qAnchorAt, ws, h.seq, h.hash).Scan(&n); err != nil || n != 1 {
			return fmt.Errorf("%w: head %d has no sealed row and no written anchor", ErrHeadMismatch, h.seq)
		}
		return nil
	case *top != h.seq:
		return fmt.Errorf("%w: head %d, last sealed row %d", ErrHeadMismatch, h.seq, *top)
	}
	rows, err := q.Query(ctx, qSeqHashes, ws, h.seq)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var rh []byte
		if err := rows.Scan(&rh); err != nil {
			return err
		}
		if n++; !bytes.Equal(rh, h.hash) {
			return fmt.Errorf("%w: row %d carries another hash than the head", ErrHeadMismatch, h.seq)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%w: %d rows at sequence %d", ErrHeadMismatch, n, h.seq)
	}
	return nil
}
