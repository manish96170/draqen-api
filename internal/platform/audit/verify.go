package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrChainBroken is returned with a Report whose Reason names the first defect. Infrastructure errors are returned as themselves.
var ErrChainBroken = errors.New("audit: hash chain is broken")

// Report is the outcome of one verification (the fields of audit_verifications, 06 12.4).
type Report struct {
	RowsChecked    int64
	FirstSeq       int64 // first and last sequence read (0 when the workspace has no sealed row)
	LastSeq        int64
	FirstBadSeq    int64 // 0 when the chain is intact or the defect has no row
	Reason         string
	AnchorsChecked int
	AnchorMismatch bool // an anchor object differs from its row, is missing, or the chain contradicts an anchor
	StoreChecked   bool // anchors were compared with the object store (the trust root); false means the database only vouches for itself
	HeadChecked    bool
}

// OK reports an intact chain; callers must also look at StoreChecked.
func (r Report) OK() bool { return r.Reason == "" }

// Verifier recomputes a workspace chain. Store is the anchor store (nil: anchors are read from the database only, StoreChecked stays false);
// CheckHead needs the SELECT of draqen_system on audit_chain_heads and a repeatable-read snapshot (VerifyDB gives both).
type Verifier struct {
	Store     objectstore.Store
	PageSize  int
	CheckHead bool
	Placement *tenancy.Placement // VerifyDB outside single_db mode (db.TxOptions.Placement)
}

func bad(rep Report, seq int64, format string, a ...any) (Report, error) {
	rep.FirstBadSeq, rep.Reason = seq, fmt.Sprintf(format, a...)
	return rep, fmt.Errorf("%w: %s", ErrChainBroken, rep.Reason)
}

// VerifyDB runs Verify in a read-only repeatable-read transaction of the system pool.
func (v Verifier) VerifyDB(ctx context.Context, d db.DB, ws uuid.UUID) (rep Report, err error) {
	err = d.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Isolation: "repeatable read", Placement: v.Placement}, func(ctx context.Context, tx db.Tx) error {
		var e error
		rep, e = v.Verify(ctx, tx, ws)
		if errors.Is(e, ErrChainBroken) {
			return nil
		}
		return e
	})
	if err == nil && !rep.OK() {
		err = fmt.Errorf("%w: %s", ErrChainBroken, rep.Reason)
	}
	return rep, err
}

// Verify reads the whole retained chain of ws through q (any role that may read it) and the written anchors.
func (v Verifier) Verify(ctx context.Context, q db.Querier, ws uuid.UUID) (Report, error) {
	rep := Report{StoreChecked: v.Store != nil}
	anchors, err := readAnchors(ctx, q, ws)
	if err != nil {
		return rep, err
	}
	if rep, err = v.checkAnchors(ctx, rep, anchors, ws); err != nil || !rep.OK() {
		return rep, orBroken(rep, err)
	}
	page := v.PageSize
	if page <= 0 || page > 10*MaxBatch {
		page = MaxBatch
	}
	var prev []byte
	var lastID uuid.UUID
	from := int64(1)
	for {
		rows, err := q.Query(ctx, qChain, ws, from, page+1)
		if err != nil {
			return rep, err
		}
		n, stop := 0, false
		for rows.Next() {
			r, err := scanRow(rows, true)
			if err != nil {
				rows.Close()
				return rep, err
			}
			if r.ID == lastID && rep.RowsChecked > 0 && r.Seq == rep.LastSeq {
				continue
			}
			n++
			if rep, prev, err = step(rep, anchors, ws, r, prev); err != nil {
				rows.Close()
				return rep, orBroken(rep, err)
			}
			lastID, stop = r.ID, n >= page
			if stop {
				break
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return rep, err
		}
		if !stop {
			break
		}
		from = rep.LastSeq
	}
	return v.finish(ctx, q, rep, anchors, ws, prev)
}

func orBroken(rep Report, err error) error {
	if err == nil && !rep.OK() {
		return fmt.Errorf("%w: %s", ErrChainBroken, rep.Reason)
	}
	return err
}

func step(rep Report, anchors []anchorRow, ws uuid.UUID, r Row, prev []byte) (Report, []byte, error) {
	if rep.RowsChecked == 0 {
		rep.FirstSeq = r.Seq
		if r.Seq == 1 {
			prev = Genesis(ws)
		} else if a := anchorEnding(anchors, r.Seq-1); a == nil || !bytes.Equal(a.root, r.PrevHash) {
			r2, e := bad(rep, r.Seq, "chain starts at sequence %d and no written anchor covers the removed prefix", r.Seq)
			return r2, prev, e
		} else {
			prev = a.root
		}
	} else if r.Seq != rep.LastSeq+1 {
		r2, e := bad(rep, r.Seq, "sequence %d follows %d (deleted, duplicated or reordered row)", r.Seq, rep.LastSeq)
		return r2, prev, e
	}
	if (r.Seq == 1 && r.PrevHash != nil) || (r.Seq > 1 && !bytes.Equal(r.PrevHash, prev)) {
		r2, e := bad(rep, r.Seq, "prev_hash of sequence %d does not match the previous row", r.Seq)
		return r2, prev, e
	}
	h, err := r.Hash(prev, r.Seq)
	if err != nil || !bytes.Equal(h, r.RowHash) {
		r2, e := bad(rep, r.Seq, "row_hash of sequence %d does not match its content", r.Seq)
		return r2, prev, e
	}
	if a := anchorEnding(anchors, r.Seq); a != nil && !bytes.Equal(a.root, h) {
		rep.AnchorMismatch = true
		r2, e := bad(rep, r.Seq, "anchor ending at sequence %d holds another root hash", r.Seq)
		return r2, prev, e
	}
	rep.RowsChecked, rep.LastSeq = rep.RowsChecked+1, r.Seq
	return rep, h, nil
}
