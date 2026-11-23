package testkit

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/admission"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fleet"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/tenantkms"
)

var (
	_ tenancy.Resolver   = (*Resolver)(nil)
	_ db.Router          = (*DBRouter)(nil)
	_ admission.Gate     = (*Gate)(nil)
	_ tenantkms.Provider = (*KMS)(nil)
	_ fleet.Runner       = (*Fleet)(nil)
)

// Resolver is an in-memory tenancy.Resolver. Put registers placements; Invalidated records Invalidate calls. List is ordered by slug.
type Resolver struct {
	mu          sync.Mutex
	byWS        map[uuid.UUID]tenancy.Placement
	Invalidated []uuid.UUID
}

func (r *Resolver) Put(p tenancy.Placement) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byWS == nil {
		r.byWS = map[uuid.UUID]tenancy.Placement{}
	}
	r.byWS[p.WorkspaceID] = p
}

func (r *Resolver) Resolve(_ context.Context, ws uuid.UUID) (tenancy.Placement, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.byWS[ws]; ok && p.Status != tenancy.StatusDeleted {
		return p, nil
	}
	return tenancy.Placement{}, tenancy.ErrUnknownTenant
}

func (r *Resolver) BySlug(ctx context.Context, slug string) (tenancy.Placement, error) {
	all, _ := r.List(ctx, tenancy.ListFilter{})
	for _, p := range all {
		if p.Slug == slug {
			return p, nil
		}
	}
	return tenancy.Placement{}, tenancy.ErrUnknownTenant
}

func (r *Resolver) Invalidate(ws uuid.UUID, _ int64) {
	r.mu.Lock()
	r.Invalidated = append(r.Invalidated, ws)
	r.mu.Unlock()
}

func (r *Resolver) List(_ context.Context, f tenancy.ListFilter) ([]tenancy.Placement, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []tenancy.Placement
	for _, p := range r.byWS {
		if p.Status == tenancy.StatusDeleted ||
			(len(f.Status) > 0 && !slices.Contains(f.Status, p.Status)) ||
			(len(f.Ring) > 0 && !slices.Contains(f.Ring, p.Ring)) ||
			(f.DatabaseRef != "" && f.DatabaseRef != p.DatabaseRef) {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// DBRouter is an in-memory db.Router: every database_ref maps to a DBs entry, else a shared fake DB. Evicted records Evict calls.
type DBRouter struct {
	mu      sync.Mutex
	DBs     map[string]db.DB
	Evicted []string
}

func (r *DBRouter) For(_ context.Context, p tenancy.Placement, _ db.Role) (db.DB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.DBs[p.DatabaseRef]; ok {
		return d, nil
	}
	return &DB{}, nil
}

func (r *DBRouter) Stats() []db.PoolStat { return nil }

func (r *DBRouter) Evict(ref string) {
	r.mu.Lock()
	r.Evicted = append(r.Evicted, ref)
	r.mu.Unlock()
}
