package audit

import (
	"bytes"
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func anchorPrefix(ws uuid.UUID) string { return "anchors/" + ws.String() + "/" }

// checkStrays lists the anchor objects of the workspace: each must be the key of a row (any status). An object without a row means a row was
// deleted or an object was planted; the verifier never trusts a database that has lost its own evidence.
func (v Verifier) checkStrays(ctx context.Context, rep Report, all []anchorRow, ws uuid.UUID) (Report, error) {
	known := make(map[string]bool, len(all))
	for _, a := range all {
		known[a.key] = true
	}
	after := ""
	for {
		infos, next, err := v.Store.List(ctx, objectstore.Audit, anchorPrefix(ws), after, objectstore.MaxListLimit)
		if err != nil {
			return rep, err
		}
		for _, i := range infos {
			if !known[i.Key] {
				rep.AnchorMismatch = true
				return bad(rep, 0, "anchor object %s has no row in audit_anchors", i.Key)
			}
		}
		if next == "" {
			return rep, nil
		}
		after = next
	}
}

// finish checks what only the end of the chain shows: an anchor past the last row (rows deleted at the tail), rows that are half sealed, and
// (CheckHead) the head against the last row. A chain with no row left is accepted only as a retention purge: the head must be there and equal the
// last written anchor, so a wipe of rows sealed after that anchor is still a finding (a wipe of anchored rows only is what retention does).
func (v Verifier) finish(ctx context.Context, q db.Querier, rep Report, all []anchorRow, ws uuid.UUID, last []byte) (Report, error) {
	lw := lastWritten(all)
	purged := rep.RowsChecked == 0 && lw != nil
	for _, a := range all {
		if a.status != "failed" && a.to > rep.LastSeq && !(purged && a.to <= lw.to) {
			rep.AnchorMismatch = true
			return bad(rep, a.to, "anchor ends at sequence %d but the chain ends at %d", a.to, rep.LastSeq)
		}
	}
	var half int
	if err := q.QueryRow(ctx, qNullSealed, ws).Scan(&half); err != nil {
		return rep, err
	}
	if half != 0 {
		return bad(rep, 0, "%d rows carry chain columns without a sequence", half)
	}
	switch {
	case lw != nil && rep.RowsChecked > 0:
		rep.UnanchoredRows = rep.LastSeq - lw.to
	case rep.RowsChecked > 0:
		rep.UnanchoredRows = rep.RowsChecked
	}
	if purged && !v.CheckHead {
		return bad(rep, lw.to, "every sealed row is gone: only the chain head can tell a retention purge from a wipe (CheckHead)")
	}
	if !v.CheckHead {
		return rep, nil
	}
	var seq int64
	var hash []byte
	err := q.QueryRow(ctx, qHeadRead, ws).Scan(&seq, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		if rep.RowsChecked == 0 && lw == nil {
			return rep, nil
		}
		return bad(rep, 0, "no chain head for a workspace with sealed rows or anchors")
	}
	if err != nil {
		return rep, err
	}
	rep.HeadChecked = true
	if purged {
		if seq != lw.to || !bytes.Equal(hash, lw.root) {
			return bad(rep, seq, "every row is gone and the head (%d) is not the last written anchor (%d)", seq, lw.to)
		}
		return rep, nil
	}
	if rep.RowsChecked > 0 && (seq != rep.LastSeq || !bytes.Equal(hash, last)) || rep.RowsChecked == 0 && seq != 0 {
		return bad(rep, seq, "head says %d, the chain ends at %d", seq, rep.LastSeq)
	}
	return rep, nil
}
