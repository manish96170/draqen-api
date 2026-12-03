package audit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type anchorRow struct {
	id           uuid.UUID
	ws           uuid.UUID
	at           time.Time
	from, to, n  int64
	root, prev   []byte
	bucket, key  string
	status       string
	written      bool
	bodyBytes    []byte
	bodyChecksum []byte
}

func readAnchors(ctx context.Context, q db.Querier, ws uuid.UUID) ([]anchorRow, error) {
	rows, err := q.Query(ctx, qAnchors, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []anchorRow
	for rows.Next() {
		var a anchorRow
		if err := rows.Scan(&a.id, &a.ws, &a.at, &a.from, &a.to, &a.n, &a.root, &a.prev, &a.bucket, &a.key, &a.status); err != nil {
			return nil, err
		}
		a.written = a.status == "written"
		if a.bodyBytes, err = anchorBody(a); err != nil {
			return nil, err
		}
		a.bodyChecksum = sum(a.bodyBytes)
		out = append(out, a)
	}
	return out, rows.Err()
}

func anchorEnding(all []anchorRow, seq int64) *anchorRow {
	for i := range all {
		if all[i].written && all[i].to == seq {
			return &all[i]
		}
	}
	return nil
}

// checkAnchors tests what needs no chain rows: the links between written anchors, and (with a store) that each object equals the body rebuilt from
// its row and that the store holds no anchor object of this workspace that the database does not know.
func (v Verifier) checkAnchors(ctx context.Context, rep Report, all []anchorRow, ws uuid.UUID) (Report, error) {
	var prev *anchorRow
	for i := range all {
		a := &all[i]
		if !a.written {
			continue
		}
		rep.AnchorsChecked++
		if (prev == nil && (a.from != 1 || a.prev != nil)) || (prev != nil && (a.from != prev.to+1 || !bytes.Equal(a.prev, prev.bodyChecksum))) {
			rep.AnchorMismatch = true
			r, e := bad(rep, a.to, "anchor ending at %d does not follow the previous anchor", a.to)
			return r, e
		}
		prev = a
		if v.Store == nil {
			continue
		}
		body, err := readObject(ctx, v.Store, a)
		if err != nil || !bytes.Equal(body, a.bodyBytes) {
			rep.AnchorMismatch = true
			if err != nil && !errors.Is(err, ports.ErrNotFound) {
				return rep, err
			}
			r, e := bad(rep, a.to, "anchor object of sequence %d is missing or differs from its row", a.to)
			return r, e
		}
	}
	if v.Store == nil {
		return rep, nil
	}
	return v.checkStrays(ctx, rep, all, ws)
}

func readObject(ctx context.Context, s objectstore.Store, a *anchorRow) ([]byte, error) {
	rc, _, err := s.Get(ctx, objectstore.Bucket(a.bucket), a.key, objectstore.GetOpts{})
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 1<<20))
}
