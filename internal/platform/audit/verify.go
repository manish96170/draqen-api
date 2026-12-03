package audit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrChainBroken is returned with a Report whose Reason names the first defect. Infrastructure errors are returned as themselves.
var ErrChainBroken = errors.New("audit: hash chain is broken")

// Report is the outcome of one verification (the fields of audit_verifications, 06 12.4). An intact report proves only what its flags say was
// compared: StoreChecked (anchors against the object store, the trust root), HeadChecked, PayloadsChecked; UnanchoredRows are sealed rows that no
// anchor covers yet, so nothing outside the database vouches for them.
type Report struct {
	RowsChecked    int64
	FirstSeq       int64 // first and last sequence read (0 when the workspace has no sealed row)
	LastSeq        int64
	FirstBadSeq    int64 // 0 when the chain is intact or the defect has no row
	Reason         string
	AnchorsChecked int // written anchors
	PendingAnchors int // anchors whose object may not exist yet; checked as evidence like the written ones
	AnchorMismatch bool
	StoreChecked   bool
	HeadChecked    bool
	UnanchoredRows int64

	PayloadsChecked                                       bool // CheckPayloads ran; the three counters then cover every audit row
	PayloadsVerified, PayloadsErased, PayloadsUnavailable int64
}

// OK reports an intact chain; callers must also look at the flags above.
func (r Report) OK() bool { return r.Reason == "" }

// Verifier recomputes a workspace chain. Store is the anchor store (nil: anchors are read from the database only, StoreChecked stays false);
// CheckHead needs the SELECT of draqen_system on audit_chain_heads and a repeatable-read snapshot (VerifyDB gives both). CheckPayloads recomputes
// the payload hash of every unerased audit_payloads row (the caller's role needs SELECT on it: the tenant role has it, the system role has not).
// RequireLock demands that every written anchor object is locked for MinRetention from its anchoring time.
type Verifier struct {
	Store         objectstore.Store
	PageSize      int
	CheckHead     bool
	CheckPayloads bool
	RequireLock   bool
	Placement     *tenancy.Placement // VerifyDB outside single_db mode (db.TxOptions.Placement)
}

func bad(rep Report, seq int64, format string, a ...any) (Report, error) {
	rep.FirstBadSeq, rep.Reason = seq, fmt.Sprintf(format, a...)
	return rep, fmt.Errorf("%w: %s", ErrChainBroken, rep.Reason)
}

func orBroken(rep Report, err error) error {
	if err == nil && !rep.OK() {
		return fmt.Errorf("%w: %s", ErrChainBroken, rep.Reason)
	}
	return err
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
	if err == nil {
		err = orBroken(rep, nil)
	}
	return rep, err
}

// cursor is the position after the last row read: the exact boundary row is skipped on the next page, nothing else (a second row of the same id or
// sequence differs in created_at or id and is a defect, never a skipped boundary).
type cursor struct {
	id      uuid.UUID
	created time.Time
	seq     int64
	set     bool
}

func (c cursor) is(r Row) bool {
	return c.set && r.ID == c.id && r.CreatedAt.Equal(c.created) && r.Seq == c.seq
}

// Verify reads the whole retained chain of ws through q (any role that may read it) and the anchors.
func (v Verifier) Verify(ctx context.Context, q db.Querier, ws uuid.UUID) (Report, error) {
	rep := Report{StoreChecked: v.Store != nil, PayloadsChecked: v.CheckPayloads}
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
	var cur cursor
	for from := int64(1); ; from = cur.seq {
		rows, err := q.Query(ctx, qChain, ws, from, page+2) // the boundary row of the last page, the page, and one row to know there is more
		if err != nil {
			return rep, err
		}
		var seen []Row
		more := false
		for rows.Next() {
			if len(seen) == page {
				more = true // the extra row read ahead: the next page starts at the last row of this one
				break
			}
			r, err := scanRow(rows, true)
			if err != nil {
				rows.Close()
				return rep, err
			}
			if cur.is(r) {
				continue
			}
			if rep, prev, err = step(rep, anchors, ws, r, prev); err != nil {
				rows.Close()
				return rep, orBroken(rep, err)
			}
			cur = cursor{r.ID, r.CreatedAt, r.Seq, true}
			seen = append(seen, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return rep, err
		}
		if rep, err = v.checkPayloads(ctx, q, rep, ws, seen); err != nil {
			return rep, orBroken(rep, err)
		}
		if !more {
			return v.finish(ctx, q, rep, anchors, ws, prev)
		}
	}
}
