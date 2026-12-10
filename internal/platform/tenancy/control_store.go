package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ControlStore reads the control plane (multi-company-deployment.md 3.2: control.tenant_placements and control.tenant_limits). It is the
// only code of the package that touches a database. Every method returns ErrUnknownTenant for a missing row.
type ControlStore interface {
	ByID(ctx context.Context, ws uuid.UUID) (Placement, error)
	BySlug(ctx context.Context, slug string) (Placement, error)
	// Limits reloads only control.tenant_limits (cached 15 s by the resolver).
	Limits(ctx context.Context, ws uuid.UUID) (Limits, error)
	// List excludes deleted placements and applies the ListFilter.
	List(ctx context.Context, f ListFilter) ([]Placement, error)
}

// pgQuerier is the read side of pgx.Tx and *pgxpool.Pool. Hand it a pool of the control database role, never a tenant transaction.
type pgQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// SQLControlStore implements ControlStore over a pgQuerier.
type SQLControlStore struct{ q pgQuerier }

var _ ControlStore = (*SQLControlStore)(nil)

// NewSQLControlStore fails on a nil pgQuerier.
func NewSQLControlStore(q pgQuerier) (*SQLControlStore, error) {
	if q == nil {
		return nil, errors.New("tenancy: NewSQLControlStore needs a pgQuerier")
	}
	return &SQLControlStore{q: q}, nil
}

const placementCols = `p.workspace_id, p.slug::text, p.database_ref, p.tier, coalesce(p.schema_name,''), coalesce(p.db_role_name,''), p.region,
 p.epoch, p.status, p.ring, p.lane, p.kms_mode, coalesce(p.kms_key_ref,''), coalesce(p.s3_bucket,''), p.s3_prefix, p.s3_scope, p.schema_epoch,
 p.migration_state, ` + limitCols

const limitCols = `coalesce(l.rate_rps,0), coalesce(l.rate_burst,0), coalesce(l.max_concurrency,0), coalesce(l.jobs_max_running,0),
 coalesce(l.jobs_per_minute,0), coalesce(l.queue_weight,0), coalesce(l.strict_concurrency,false), coalesce(l.max_upload_bytes,0),
 coalesce(l.max_db_bytes_soft,0), coalesce(l.max_db_bytes_hard,0), coalesce(l.max_storage_bytes,0), coalesce(l.kill_switches,'{}'::jsonb)`

const fromPlacements = ` FROM control.tenant_placements p LEFT JOIN control.tenant_limits l ON l.workspace_id = p.workspace_id`

func (s *SQLControlStore) ByID(ctx context.Context, ws uuid.UUID) (Placement, error) {
	return s.one(ctx, "SELECT "+placementCols+fromPlacements+" WHERE p.workspace_id = $1 AND p.deleted_at IS NULL", ws)
}

func (s *SQLControlStore) BySlug(ctx context.Context, slug string) (Placement, error) {
	return s.one(ctx, "SELECT "+placementCols+fromPlacements+" WHERE p.slug = $1 AND p.deleted_at IS NULL", strings.ToLower(slug))
}

func (s *SQLControlStore) one(ctx context.Context, q string, arg any) (Placement, error) {
	rows, err := s.q.Query(ctx, q, arg)
	if err != nil {
		return Placement{}, fmt.Errorf("tenancy: control store: %w", err)
	}
	out, err := collect(rows)
	if err != nil {
		return Placement{}, err
	}
	if len(out) == 0 {
		return Placement{}, ErrUnknownTenant
	}
	return out[0], nil
}

func (s *SQLControlStore) Limits(ctx context.Context, ws uuid.UUID) (Limits, error) {
	p, err := s.ByID(ctx, ws)
	return p.Limits, err
}

// List filters in SQL; an empty slice or string matches everything. ActiveSince uses the placement's updated_at as the activity hint.
func (s *SQLControlStore) List(ctx context.Context, f ListFilter) ([]Placement, error) {
	statuses := make([]string, len(f.Status))
	for i, st := range f.Status {
		statuses[i] = string(st)
	}
	var since *time.Time
	if !f.ActiveSince.IsZero() {
		since = &f.ActiveSince
	}
	rows, err := s.q.Query(ctx, "SELECT "+placementCols+fromPlacements+` WHERE p.deleted_at IS NULL AND p.status <> 'deleted'
 AND (cardinality($1::text[]) = 0 OR p.status = ANY($1)) AND (cardinality($2::text[]) = 0 OR p.ring = ANY($2))
 AND ($3 = '' OR p.database_ref = $3) AND ($4::timestamptz IS NULL OR p.updated_at >= $4) ORDER BY p.slug`,
		statuses, nonNil(f.Ring), f.DatabaseRef, since)
	if err != nil {
		return nil, fmt.Errorf("tenancy: control store: %w", err)
	}
	return collect(rows)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
