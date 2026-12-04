package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// plan runs under a per-workspace advisory lock (two anchor writers never plan at once) and reads the head without locking it. It returns the anchor to write: the oldest unfinished one, else a new pending row for the sealed head (rows up to
// head.seq are sealed by construction: only the sealer moves the head and lockHead ties it to the rows), else nil.
func (a *Anchorer) plan(ctx context.Context, tx db.Tx, ws uuid.UUID, now time.Time) (*anchorRow, error) {
	if _, err := tx.Exec(ctx, qAnchorLock, ws.String()); err != nil {
		return nil, err
	}
	h, ok, err := stableHead(ctx, tx, ws)
	if err != nil || !ok {
		return nil, err
	}
	all, err := readAnchors(ctx, tx, ws)
	if err != nil {
		return nil, err
	}
	var last *anchorRow
	for i := range all {
		if all[i].written {
			last = &all[i]
		} else if all[i].status == "pending" {
			return &all[i], nil
		} else {
			return nil, fmt.Errorf("%w: anchor ending at %d is failed", ErrAnchorConflict, all[i].to)
		}
	}
	next := anchorRow{ws: ws, at: now.UTC().Truncate(time.Microsecond), from: 1, to: h.seq, root: h.hash, bucket: string(objectstore.Audit), key: anchorKey(ws, now)}
	if last != nil {
		if h.seq <= last.to {
			return nil, nil
		}
		next.from, next.prev = last.to+1, last.bodyChecksum
	}
	if h.seq == 0 {
		return nil, nil
	}
	for _, x := range all {
		if x.key == next.key {
			return nil, nil // one anchor per hour: the rows sealed since wait for the next hour
		}
	}
	next.n = next.to - next.from + 1
	if err := tx.QueryRow(ctx, qAnchorNew, ws, next.at, next.from, next.to, next.root, next.n, next.prev, next.bucket, next.key).Scan(&next.id); err != nil {
		return nil, err
	}
	if next.bodyBytes, err = anchorBody(next); err != nil {
		return nil, err
	}
	return &next, nil
}

// put writes the body with a conditional put, so a retry after a crash finds its own object (same bytes) and an altered or planted object is a
// conflict. The lock term runs from the call time.
func (a *Anchorer) put(ctx context.Context, t *anchorRow, now time.Time) (objectstore.Info, error) {
	o := objectstore.PutOpts{IfNoneMatch: true, ContentType: "application/json"}
	if a.cfg.Retention > 0 {
		o.RetainUntil = t.at.Add(a.cfg.Retention)
	}
	info, err := a.cfg.Store.Put(ctx, objectstore.Bucket(t.bucket), t.key, bytes.NewReader(t.bodyBytes), o)
	if err == nil {
		return info, a.receipt(t, info)
	}
	if !errors.Is(err, ports.ErrConflict) {
		return info, err
	}
	body, _, rerr := readObject(ctx, a.cfg.Store, t)
	if rerr != nil {
		return objectstore.Info{}, rerr
	}
	if !bytes.Equal(body, t.bodyBytes) {
		_ = a.d.WithTx(ctx, sysTx(a.cfg.Config), func(ctx context.Context, tx db.Tx) error {
			_, e := tx.Exec(ctx, qAnchorFail, t.id)
			return e
		})
		return objectstore.Info{}, fmt.Errorf("%w: %s", ErrAnchorConflict, t.key)
	}
	info, err = a.cfg.Store.Head(ctx, objectstore.Bucket(t.bucket), t.key)
	if err != nil {
		return info, err
	}
	return info, a.receipt(t, info)
}

// receipt checks what the store says it kept, not what was asked: the object must be locked until the anchoring time plus the retention.
func (a *Anchorer) receipt(t *anchorRow, info objectstore.Info) error {
	if a.cfg.Retention > 0 && info.RetainUntil.Before(t.at.Add(a.cfg.Retention)) {
		return fmt.Errorf("%w: %s retains until %s", ErrLockReceipt, t.key, info.RetainUntil.Format(time.RFC3339))
	}
	return nil
}

func markWritten(ctx context.Context, tx db.Tx, t *anchorRow, info objectstore.Info) error {
	var lock *time.Time
	if !info.RetainUntil.IsZero() {
		lock = &info.RetainUntil
	}
	var ver *string
	if info.VersionID != "" {
		ver = &info.VersionID
	}
	_, err := tx.Exec(ctx, qAnchorDone, t.id, ver, lock)
	return err
}
