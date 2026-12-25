package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// VisibilityLimits are the settings-backed limits of the visibility write path.
type VisibilityLimits struct {
	MaxFilterBytes   int
	PreviewPerMinute int
	MaxPlanCost      float64
}

// SettingsPort reads the workspace settings of the visibility layer. The registry rows (customers.visibility_mode and the filter limits) are not seeded yet
// (lane A), so the production adapter is not wired; a nil port means the recommended defaults and an unset workspace mode.
type SettingsPort interface {
	Limits(ctx context.Context, q db.Querier, ws uuid.UUID) (VisibilityLimits, error)
	// WorkspaceMode is customers.visibility_mode at workspace scope; "" when unset. A team-scope value is never returned (RULE-49).
	WorkspaceMode(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
}

// StaticVisibilitySettings is the in-memory SettingsPort (the fake until the registry rows exist).
type StaticVisibilitySettings struct {
	Max  VisibilityLimits
	Mode string
}

func (f StaticVisibilitySettings) Limits(context.Context, db.Querier, uuid.UUID) (VisibilityLimits, error) {
	return f.Max, nil
}

func (f StaticVisibilitySettings) WorkspaceMode(context.Context, db.Querier, uuid.UUID) (string, error) {
	return f.Mode, nil
}

// FilterCompiler compiles a validated visibility filter to a fragment over the issues table aliased alias, with placeholders only (the F07 compile entry
// for the customer visibility filter; U-32 is the provider of the read path). Until it exists the service refuses a filter (ErrNoFilterCompiler).
type FilterCompiler interface {
	Fragment(ctx context.Context, q db.Querier, ws uuid.UUID, filter json.RawMessage, alias string) (sqlb.Fragment, error)
}

// CustomFieldLookup tells whether a custom field definition exists and is customer_visible (03). A nil port means no custom field is allowed in a filter.
type CustomFieldLookup interface {
	CustomerVisible(ctx context.Context, q db.Querier, ws uuid.UUID, key string) (bool, error)
}

// ScopeCache caches CustomerScope keyed by (workspace, customer, customer version): a write moves the version, so a stale entry is never read; Invalidate
// and InvalidateWorkspace drop entries early (setting changes, the event consumer of lane A). TTL is ScopeTTL.
type ScopeCache interface {
	Get(ws, customer uuid.UUID, version int, workspaceMode string) (CustomerScope, bool)
	Put(ws, customer uuid.UUID, sc CustomerScope)
	Invalidate(ws, customer uuid.UUID)
	InvalidateWorkspace(ws uuid.UUID)
}

// PlanEstimate is the planner row estimate and total cost of a statement.
type PlanEstimate struct {
	Rows int64
	Cost float64
}

// VisSide is one side of a preview: the hide label and the compiled filter (nil = no filter).
type VisSide struct {
	HideLabel *uuid.UUID
	Filter    sqlb.Fragment
}

// VisibilityStore is the SQL of the visibility settings. Every call runs on the querier of a tenant transaction.
type VisibilityStore interface {
	// LabelKeyShare locks the label FOR KEY SHARE (lock order 4b) and reports whether it exists.
	LabelKeyShare(ctx context.Context, q db.Querier, ws, label uuid.UUID) (bool, error)
	// SaveVisibility writes the four settings of c, version+1 and visibility_filter_version+bump, guarded by c.Version.
	SaveVisibility(ctx context.Context, q db.Querier, c Customer, bump int) (Customer, error)
	// ExplainRows is the planner's row estimate of the filter over the issues of one customer.
	ExplainRows(ctx context.Context, q db.Querier, ws, customer uuid.UUID, f sqlb.Fragment) (PlanEstimate, error)
	// MissingIDs returns the ids of kind (teams, type, labels, components, project) that do not exist in the workspace.
	MissingIDs(ctx context.Context, q db.Querier, ws uuid.UUID, kind string, ids []uuid.UUID) ([]uuid.UUID, error)
	// PreviewCount counts issues visible under from and not under to, among those the actor may read, bounded by PreviewCap.
	PreviewCount(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID, from, to VisSide) (n int, capped bool, err error)
	MemberCount(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error)
}

// VisibilityJobStore is the SQL of the recompute job: the customer row FOR SHARE and the flip scan of its issues.
type VisibilityJobStore interface {
	LockShare(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (Customer, error)
	// FlipPage returns up to limit issues of the customer after the cursor, ascending id, with their org-shape visibility under both sides. Issues under a
	// security level are never returned (the job has no elevated read: it understates and never discloses).
	FlipPage(ctx context.Context, q db.Querier, ws, customer, after uuid.UUID, limit int, from, to VisSide) ([]FlipRow, error)
	// CountRestricted counts the live issues of the customer under a security level: the ones FlipPage skips.
	CountRestricted(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error)
}

var _ VisibilityJobStore = PgStore{}
