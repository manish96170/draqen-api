package customers

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// RebaseKind is the job kind of the rebase (seeded in job_kinds, queue jobs-bulk).
const RebaseKind = "customer.arr_rebase"

// RebasePayload is the payload of RebaseKind: the content version and the monotonic settings version of the table the job was queued for. A run whose
// settings version is no longer the current one writes nothing (the job of the newer save owns the rows), even when the content is back to the same
// hash (A, B, A).
type RebasePayload struct {
	// Mode is ModeWorkspace (a table save: scan, convert, follow-ups) or ModeEdit (one customer write: follow-ups only). Empty means workspace. The payload
	// holds ids and versions only, never a financial value.
	Mode            string    `json:"mode,omitempty"`
	CustomerID      uuid.UUID `json:"customer_id,omitempty"`
	CustomerVersion int       `json:"customer_version,omitempty"`
	FXVersion       string    `json:"fx_version"`
	SettingsVersion int       `json:"settings_version"`
}

// Modes of the rebase job.
const (
	ModeWorkspace = "workspace"
	ModeEdit      = "edit"
)

// RebaseDedupeKey is the queue dedupe key of a save: the queue dedupes against queued AND running jobs, so a content hash alone would hand the second A
// of A, B, A the first A job. The monotonic settings version never repeats.
func RebaseDedupeKey(ws uuid.UUID, settingsVersion int) string {
	return RebaseKind + ":" + ws.String() + ":" + strconv.Itoa(settingsVersion)
}

func (s *Service) enqueue() EnqueueFunc {
	if s.opt.Enqueue != nil {
		return s.opt.Enqueue
	}
	return jobs.EnqueueKind
}

// PutFXRates is putFxRates: customer.tier.manage only (contract x-permissions); the body is the GET projection for the reader's own read decision. One transaction: the FX lock, the stored table
// FOR UPDATE, the checks, the save, customer_fx_rates.updated and the customer.arr_rebase job. A table with the version already stored is a no-op: no
// event, no job. LOCK ORDER: the exclusive FX lock first (step 0), then the settings row. Customer writers that convert ARR and every rebase batch hold the SHARED
// FX lock, so a save waits for them and none of them sees a half-saved table.
func (s *Service) PutFXRates(ctx context.Context, actor reqctx.Actor, in FXInput) (out FXView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = s.fxReady(); err != nil {
		return out, err
	}
	t, err := ParseTable(in.Base, in.Rates, in.AsOf, clock.From(ctx).Now())
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.putFX(ctx, tx, actor, ws, in, t)
		return err
	})
	return out, err
}

func (s *Service) putFX(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in FXInput, t Table) (FXView, error) {
	if err := s.authz.Require(ctx, actor, AtomTierManage, authz.Scope{}, false); err != nil {
		return FXView{}, err
	}
	canRead, err := s.canReadFX(ctx, actor)
	if err != nil {
		return FXView{}, err
	}
	withMissing := false
	if canRead {
		if withMissing, err = s.fxMissingAllowed(ctx, actor); err != nil {
			return FXView{}, err
		}
	}
	if err = s.store.LockFX(ctx, tx, ws); err != nil { // lock order step 0 (service_tier_lock.go): before the tier locks
		return FXView{}, err
	}
	old, err := s.opt.FX.LoadFX(ctx, tx, ws, true)
	if err != nil {
		return FXView{}, err
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != old.Version {
		cur, err := s.fxView(ctx, tx, ws, old, canRead, withMissing)
		if err != nil {
			return FXView{}, err
		}
		return FXView{}, VersionConflict(cur)
	}
	if old.Table.Base != t.Base && !in.ConfirmRebase {
		return FXView{}, fieldErr("confirm_rebase", CodeRebaseConfirm, "Changing the base currency rebases every ARR: send confirm_rebase=true.")
	}
	if old.Found && old.Table.Version() == t.Version() {
		return s.fxView(ctx, tx, ws, old, canRead, withMissing)
	}
	n, err := s.opt.FX.SaveFX(ctx, tx, ws, t)
	if err != nil {
		return FXView{}, err
	}
	out, err := s.fxView(ctx, tx, ws, FXStored{Found: true, Table: t, Version: n}, canRead, withMissing)
	if err != nil {
		return FXView{}, err
	}
	missing, err := s.store.FXMissingCount(ctx, tx, ws, t.Base, t.codes())
	if err != nil {
		return FXView{}, err
	}
	prev := ""
	if old.Found {
		prev = old.Table.Version()
	}
	ver := t.Version()
	if _, err = s.enqueue()(ctx, tx, RebaseKind, RebasePayload{Mode: ModeWorkspace, FXVersion: ver, SettingsVersion: n}, jobs.JobOpts{DedupeKey: RebaseDedupeKey(ws, n)}); err != nil {
		return FXView{}, err
	}
	ev := EventFXRatesUpdated(ws, n, t.Base, t.AsOf, len(t.Rates), ver, missing, old.Table.Base, prev)
	return out, emitAll(ctx, tx, []events.Event{ev})
}

// canReadFX is the GET decision (customer.read): a tier manager without it still saves the table, but no body of the PUT or of a 409 shows the table.
func (s *Service) canReadFX(ctx context.Context, actor reqctx.Actor) (bool, error) {
	switch err := s.requireTierRead(ctx, actor); {
	case err == nil:
		return true, nil
	case isForbidden(err):
		return false, nil
	default:
		return false, err
	}
}

func isForbidden(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeForbidden
}
