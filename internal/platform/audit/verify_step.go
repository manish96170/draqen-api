package audit

import (
	"bytes"

	"github.com/google/uuid"
)

// step checks one row against the previous hash, its own hash and any anchor that ends at it, and advances the report.
func step(rep Report, anchors []anchorRow, ws uuid.UUID, r Row, prev []byte) (Report, []byte, error) {
	fail := func(seq int64, f string, a ...any) (Report, []byte, error) {
		r2, e := bad(rep, seq, f, a...)
		return r2, prev, e
	}
	if rep.RowsChecked == 0 {
		rep.FirstSeq = r.Seq
		if r.Seq == 1 {
			prev = Genesis(ws)
		} else if a := anchorEnding(anchors, r.Seq-1, true); a == nil || !bytes.Equal(a.root, r.PrevHash) {
			return fail(r.Seq, "chain starts at sequence %d and no written anchor covers the removed prefix", r.Seq)
		} else {
			prev = a.root
		}
	} else if r.Seq != rep.LastSeq+1 {
		return fail(r.Seq, "sequence %d follows %d (deleted, duplicated or reordered row)", r.Seq, rep.LastSeq)
	}
	if (r.Seq == 1 && r.PrevHash != nil) || (r.Seq > 1 && !bytes.Equal(r.PrevHash, prev)) {
		return fail(r.Seq, "prev_hash of sequence %d does not match the previous row", r.Seq)
	}
	h, err := r.Hash(prev, r.Seq)
	if err != nil || !bytes.Equal(h, r.RowHash) {
		return fail(r.Seq, "row_hash of sequence %d does not match its content", r.Seq)
	}
	if a := anchorEnding(anchors, r.Seq, false); a != nil && !bytes.Equal(a.root, h) {
		rep.AnchorMismatch = true
		return fail(r.Seq, "anchor ending at sequence %d holds another root hash", r.Seq)
	}
	rep.RowsChecked, rep.LastSeq = rep.RowsChecked+1, r.Seq
	return rep, h, nil
}
