package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// FXAPI is the rate-table part of the customer interface; handlers (F14-U-10 http, not wired) call only this.
type FXAPI interface {
	GetFXRates(ctx context.Context, actor reqctx.Actor) (FXView, error)
	PutFXRates(ctx context.Context, actor reqctx.Actor, in FXInput) (FXView, error)
}

// FXStored is the stored table: Found is false when the workspace never saved one (the base is then the customers.currency setting, no rates).
// Version is the settings row version (0 when absent), the expected_version of the contract.
type FXStored struct {
	Found   bool
	Table   Table
	Version int
}

// FXSettings is the access to the workspace settings customers.fx_rates and customers.currency. The settings registry rows are not in the registry
// yet (lane A/B), so the production adapter is not wired: MarshalFXSetting and ParseFXSetting are the stored form of customers.fx_rates.
type FXSettings interface {
	// LoadFX reads the table; lock takes the row FOR UPDATE (the writer).
	LoadFX(ctx context.Context, q db.Querier, ws uuid.UUID, lock bool) (FXStored, error)
	// SaveFX writes customers.fx_rates and customers.currency (= t.Base) and returns the new settings version. CONTRACT: the version is strictly
	// increasing per workspace and never reused, for every committed change (the event key, the rebase dedupe key and the stale-job check all rely on
	// it); an adapter checks itself with CheckFXSettingsVersions.
	SaveFX(ctx context.Context, tx db.Tx, ws uuid.UUID, t Table) (int, error)
}

// FXNotifier raises the missing-rate system_notice (RULE-56) to the holders of customer.tier.manage. The notifier sends at most one notice per
// dedupeKey inside window (24 h) and carries currency codes only.
type FXNotifier interface {
	MissingRates(ctx context.Context, tx db.Tx, ws uuid.UUID, currencies []string, dedupeKey string, window time.Duration) error
}

// EnqueueFunc is jobs.EnqueueKind (the default of Options.Enqueue): a test seam to observe the jobs a writer queues.
type EnqueueFunc func(ctx context.Context, tx db.Tx, kind string, payload any, opts jobs.JobOpts) (uuid.UUID, error)

// RebaseRow is a customer whose arr_base_cents is not at the current fx_version.
type RebaseRow struct {
	ID       uuid.UUID
	ARRCents int64
	Currency string
}

// FXStore is the SQL of the FX layer. Every call runs on the querier of a tenant transaction; ws is named in every statement.
type FXStore interface {
	// LockFX takes the transaction advisory lock of the FX writers of a workspace (no other writer takes it).
	LockFX(ctx context.Context, q db.Querier, ws uuid.UUID) error
	// LockFXShared takes the SHARED form of the same lock: a customer writer that converts ARR, and every rebase batch, hold it until commit, so a table
	// save (exclusive) never interleaves with them.
	LockFXShared(ctx context.Context, q db.Querier, ws uuid.UUID) error
	// FXMissing lists (sorted, at most limit) the currencies of live customers with an ARR that are neither base nor in have.
	FXMissing(ctx context.Context, q db.Querier, ws uuid.UUID, base string, have []string, limit int) ([]string, error)
	// FXMissingCount counts those customers.
	FXMissingCount(ctx context.Context, q db.Querier, ws uuid.UUID, base string, have []string) (int, error)
	// RebaseBatch locks (ascending id) up to limit customers with an ARR whose arr_base_fx_version is not version.
	// Rows held by another transaction are skipped (SKIP LOCKED), so a batch never waits on a customer row while it holds the shared FX lock; deleted
	// and merged-away customers are not selected.
	RebaseBatch(ctx context.Context, q db.Querier, ws uuid.UUID, version string, limit int) ([]RebaseRow, error)
	// RebasePending counts the selectable customers not at version, locked or not (what an empty RebaseBatch left behind).
	RebasePending(ctx context.Context, q db.Querier, ws uuid.UUID, version string) (int, error)
	// RebaseApply sets arr_base_cents (nil = no rate) and arr_base_fx_version on the rows.
	RebaseApply(ctx context.Context, q db.Querier, ws uuid.UUID, version string, ids []uuid.UUID, bases []*int64) error
	// CustomerLive reports whether the customer exists and is not deleted.
	CustomerLive(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error)
	HealthEnabled(ctx context.Context, q db.Querier, ws uuid.UUID) (bool, error)
}
