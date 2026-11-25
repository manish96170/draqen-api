package entitlements

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// LicenseState is the verified result for one licence, produced by a trusted verifier (F25 licensing: signature, key id, status). The raw
// licence, its signature and any secret never reach this package.
type LicenseState struct {
	Status     string // "active" is the only status that grants anything
	ValidUntil time.Time
	Features   map[string]json.RawMessage // verified payload overrides (06 13.6 payload.features)
}

// LicenseSource returns the verified state of the licence of a workspace plan. It runs outside the loader's tenant transaction (the licences
// table is SYS-ONLY: the Postgres implementation needs the system-role path of U58). Any error means "unknown".
type LicenseSource interface {
	License(ctx context.Context, ws uuid.UUID, licenseID uuid.UUID) (LicenseState, error)
}

// WithFallbackHook installs the callback that counts a licence-backed plan resolved as Free (reason license_missing, license_no_verifier,
// license_unreadable, license_inactive, license_expired); the boot wiring points it at the metric entitlement_license_fallback{reason}. A plain
// function, not an obs.Metrics call, so the lockorder analysis of the flush goroutine does not fan out over every Metrics implementation.
func WithFallbackHook(f func(ctx context.Context, reason string)) PgOption {
	return func(l *PgLoader) { l.onFall = f }
}

// WithLicenses installs the verifier. Without one, a licence-backed plan (workspace_plans.source = 'license' or a license_id) is Free.
func WithLicenses(s LicenseSource) PgOption { return func(l *PgLoader) { l.lic = s } }

type verdict struct {
	free     bool
	reason   string
	until    time.Time
	features map[string]json.RawMessage
}

// licenceRef reads the licence link of the plan row.
func licenceRef(ctx context.Context, tx db.Tx, ws uuid.UUID) (backed bool, id *uuid.UUID, err error) {
	var source string
	b := &pgx.Batch{}
	b.Queue(`SELECT source, license_id FROM workspace_plans WHERE workspace_id = $1`, ws)
	br := tx.SendBatch(ctx, b)
	err = br.QueryRow().Scan(&source, &id)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil, nil
	}
	return source == "license" || id != nil, id, err
}

// judge turns the verified licence into what the plan may use. An expired, inactive, unknown or unreadable licence NEVER keeps paid access:
// the plan falls back to Free and the reason goes to the fallback hook (the metric) (no grace for a licence here: F25 owner decides, 06 13.6 says "as 13.4").
func (l *PgLoader) judge(ctx context.Context, ws uuid.UUID, id *uuid.UUID) verdict {
	deny := func(reason string) verdict { return verdict{free: true, reason: "license_" + reason} }
	switch {
	case id == nil:
		return deny("missing")
	case isNil(l.lic):
		return deny("no_verifier")
	}
	st, err := l.lic.License(ctx, ws, *id)
	switch {
	case err != nil:
		return deny("unreadable")
	case st.Status != "active":
		return deny("inactive")
	case !st.ValidUntil.After(l.clk.Now()):
		return deny("expired")
	}
	return verdict{until: st.ValidUntil, features: st.Features}
}
