package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	version      *string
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
		if err := rows.Scan(&a.id, &a.ws, &a.at, &a.from, &a.to, &a.n, &a.root, &a.prev, &a.bucket, &a.key, &a.status, &a.version); err != nil {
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

// anchorEnding finds the anchor that ends at seq. A pending anchor is evidence like a written one (its root must match the chain); only a
// written anchor may stand for a purged prefix. A failed anchor is never evidence.
func anchorEnding(all []anchorRow, seq int64, writtenOnly bool) *anchorRow {
	for i := range all {
		if all[i].to == seq && all[i].status != "failed" && (all[i].written || !writtenOnly) {
			return &all[i]
		}
	}
	return nil
}

func lastWritten(all []anchorRow) *anchorRow {
	var l *anchorRow
	for i := range all {
		if all[i].written {
			l = &all[i]
		}
	}
	return l
}

// checkAnchors tests what needs no chain rows. A failed anchor is a finding. Pending and written anchors must link to each other, a written one may
// not follow a pending one (a demotion would otherwise hide it), and with a store each object must equal the body rebuilt from its row (a pending
// anchor whose object is not there yet is the one allowed absence); the store may hold no object of this workspace that the database does not know.
func (v Verifier) checkAnchors(ctx context.Context, rep Report, all []anchorRow, ws uuid.UUID) (Report, error) {
	var prev *anchorRow
	for i := range all {
		a := &all[i]
		switch {
		case a.status == "failed":
			rep.AnchorMismatch = true
			return bad(rep, a.to, "anchor ending at %d is failed", a.to)
		case a.written && prev != nil && !prev.written:
			rep.AnchorMismatch = true
			return bad(rep, a.to, "written anchor ending at %d follows a pending one", a.to)
		}
		if a.written {
			rep.AnchorsChecked++
		} else {
			rep.PendingAnchors++
		}
		if (prev == nil && (a.from != 1 || a.prev != nil)) || (prev != nil && (a.from != prev.to+1 || !bytes.Equal(a.prev, prev.bodyChecksum))) {
			rep.AnchorMismatch = true
			return bad(rep, a.to, "anchor ending at %d does not follow the previous anchor", a.to)
		}
		prev = a
		if v.Store == nil {
			continue
		}
		body, info, err := readObject(ctx, v.Store, a)
		switch {
		case errors.Is(err, ports.ErrNotFound) && !a.written:
			// A pending anchor has no object only before its put. A delete marker over a locked version looks the same through this port, and a
			// database owner can demote a written anchor and clear its version: the absence is not evidence, so the result is incomplete.
			rep.IncompleteReason = fmt.Sprintf("pending anchor ending at %d has no visible object: a hidden version cannot be ruled out", a.to)
			continue
		case err != nil && !errors.Is(err, ports.ErrNotFound):
			return rep, err
		case err != nil || !bytes.Equal(body, a.bodyBytes), a.version != nil && info.VersionID != "" && info.VersionID != *a.version,
			v.RequireLock && a.written && info.RetainUntil.Before(a.at.Add(MinRetention)):
			rep.AnchorMismatch = true
			return bad(rep, a.to, "anchor object of sequence %d is missing, differs from its row, or is not locked as required", a.to)
		}
	}
	if v.Store == nil {
		return rep, nil
	}
	return v.checkStrays(ctx, rep, all, ws)
}

// readObject reads the exact version the database recorded. A store that cannot serve it is an error, not a reason to read the latest object (a
// newer version or a delete marker could hide the original). No recorded version means a sink without versions, which must hold one object per key.
func readObject(ctx context.Context, s objectstore.Store, a *anchorRow) ([]byte, objectstore.Info, error) {
	var o objectstore.GetOpts
	if a.version != nil {
		o.VersionID = *a.version
	}
	rc, info, err := s.Get(ctx, objectstore.Bucket(a.bucket), a.key, o)
	if err != nil {
		return nil, objectstore.Info{}, err
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	return b, info, err
}
