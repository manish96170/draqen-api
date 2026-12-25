package customers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// VisibilityBatchSize is the issues one recompute page reads and emits in ONE transaction (one sync_id per page).
const VisibilityBatchSize = 1000

// VisibilityJob is customer.visibility_recompute (F14 8.10, RULE-52): after a saved change of mode, filter or hide label it emits issue.visibility_changed for
// the issues of ONE customer whose org-shape visibility flipped between the payload's Previous settings and the customer's CURRENT row (the payload versions
// are never trusted: a newer save does not make an older job skip, because each job owns its Previous; the idempotency key of an event holds the payload's
// customer version and the attempt: the outbox refuses a repeated key and would roll the page back, so a retry re-announces under fresh keys, which is
// harmless: a gain or a loss is idempotent for its consumers). Jobs of one customer run serially, oldest
// first (GroupKey of the enqueue). Keyset pages of VisibilityBatchSize, ONE transaction each: the customer row FOR SHARE (lock order step 4, so a settings save
// waits for the page and the page never reads half a save), the flip scan, the events. The claim is renewed per page and ctx.Err() is checked before each.
// A mode change alone flips no org-shape visibility and announces nothing (per-contact audiences need the contact ids: not built). Issues under a security level are skipped (no elevated read: understated, never disclosed). Not registered (no registration wiring yet).
type VisibilityJob struct {
	DB       db.DB
	Store    VisibilityJobStore // nil: PgStore
	Compiler FilterCompiler     // nil: a filter on either side fails the job (fail closed)
	Batch    int
	// Emit stages the events of a page (nil: the events unit through emitAll). A test seam.
	Emit func(ctx context.Context, tx db.Tx, evs []events.Event) error
	// ReportRestricted receives the number of security-level issues skipped by a run (also logged). Optional.
	ReportRestricted func(n int)
	// Report receives the issues announced by committed pages. Optional.
	Report func(emitted int)
	// AfterPage is called after a page committed (an error ends the run): a test seam.
	AfterPage func(page int) error
}

// Register adds the handler to a registry (lane A registers it at start-up).
func (j VisibilityJob) Register(r jobs.Registry) { r.Register(VisibilityRecomputeKind, j.Run) }

func (j VisibilityJob) store() VisibilityJobStore {
	if j.Store != nil {
		return j.Store
	}
	return PgStore{}
}

func (j VisibilityJob) Run(ctx context.Context, run jobs.Run) error {
	var p VisibilityPayload
	if run.Workspace == uuid.Nil || j.DB == nil || json.Unmarshal(run.Payload, &p) != nil || p.CustomerID == uuid.Nil {
		return ErrBadVisibilityJob
	}
	size := j.Batch
	if size <= 0 || size > VisibilityBatchSize {
		size = VisibilityBatchSize
	}
	total, page := 0, 0
	defer func() {
		if j.Report != nil {
			j.Report(total)
		}
	}()
	for after := uuid.Nil; ; {
		if err := ctx.Err(); err != nil { // a lost claim cancels the context: stop before another write
			return err
		}
		var out visPage
		err := j.DB.WithTx(ctx, db.TxOptions{Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) (err error) {
			out, err = j.page(ctx, tx, run.Workspace, run.Attempt, p, after, size)
			return err
		})
		if err != nil {
			return err
		}
		total += out.emitted
		if out.done {
			return nil
		}
		after = out.last
		page++
		beat(run, total)
		if j.AfterPage != nil {
			if err = j.AfterPage(page); err != nil {
				return err
			}
		}
	}
}

type visPage struct {
	last    uuid.UUID
	emitted int
	done    bool
}

func (j VisibilityJob) page(ctx context.Context, tx db.Tx, ws uuid.UUID, attempt int, p VisibilityPayload, after uuid.UUID, size int) (visPage, error) {
	cur, err := j.store().LockShare(ctx, tx, ws, p.CustomerID)
	if isNotFound(err) {
		return visPage{done: true}, nil // the customer is gone: nothing to announce
	}
	if err != nil {
		return visPage{}, err
	}
	d, err := j.diff(ctx, tx, ws, p.Previous, cur)
	if err != nil || !d.any() {
		return visPage{done: true}, err
	}
	rows, err := j.store().FlipPage(ctx, tx, ws, cur.ID, after, size, d.from, d.to)
	if err != nil || len(rows) == 0 {
		return visPage{done: true}, err
	}
	if after == uuid.Nil { // once per run: the issues no tombstone can be computed for
		n, err := j.store().CountRestricted(ctx, tx, ws, cur.ID)
		if err != nil {
			return visPage{}, err
		}
		if n > 0 {
			slog.Info("customers: visibility_recompute skipped security-level issues", "workspace_id", ws, "job_kind", VisibilityRecomputeKind, "skipped", n)
		}
		if j.ReportRestricted != nil {
			j.ReportRestricted(n)
		}
	}
	evs := d.events(rows, cur.ID, p.Version, attempt)
	if len(evs) > 0 {
		if err = j.emit(ctx, tx, evs); err != nil {
			return visPage{}, err
		}
	}
	return visPage{last: rows[len(rows)-1].ID, emitted: len(evs), done: len(rows) < size}, nil
}

func (j VisibilityJob) emit(ctx context.Context, tx db.Tx, evs []events.Event) error {
	if j.Emit != nil {
		return j.Emit(ctx, tx, evs)
	}
	return emitAll(ctx, tx, evs)
}

func isNotFound(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeNotFound
}
