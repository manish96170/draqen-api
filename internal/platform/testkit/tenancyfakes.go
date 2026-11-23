package testkit

import (
	"context"
	"errors"
	"maps"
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
	_ tenantkms.Store    = (*tenantkms.MemStore)(nil)
	_ fleet.Runner       = (*Fleet)(nil)
)

// Resolver is an in-memory tenancy.Resolver. Put registers placements; InvalidatedIDs reports Invalidate calls. List is ordered by slug.
// Placements are deep-copied on the way in and out, so callers never alias the kill-switch map.
type Resolver struct {
	mu          sync.Mutex
	byWS        map[uuid.UUID]tenancy.Placement
	invalidated []uuid.UUID
}

func clonePlacement(p tenancy.Placement) tenancy.Placement {
	p.Limits.KillSwitches = maps.Clone(p.Limits.KillSwitches)
	return p
}

func (r *Resolver) Put(p tenancy.Placement) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byWS == nil {
		r.byWS = map[uuid.UUID]tenancy.Placement{}
	}
	r.byWS[p.WorkspaceID] = clonePlacement(p)
}

// InvalidatedIDs returns a snapshot of the workspaces passed to Invalidate, in call order.
func (r *Resolver) InvalidatedIDs() []uuid.UUID {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.invalidated)
}

func (r *Resolver) Resolve(_ context.Context, ws uuid.UUID) (tenancy.Placement, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.byWS[ws]; ok && p.Status != tenancy.StatusDeleted {
		return clonePlacement(p), nil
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
	r.invalidated = append(r.invalidated, ws)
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
		out = append(out, clonePlacement(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// ErrNoRoute is returned by DBRouter.For for a (database_ref, role) pair that was not registered (fail closed, DEC-1).
var ErrNoRoute = errors.New("testkit: no route for database_ref and role")

type route struct {
	ref  string
	role db.Role
}

// DBRouter is an in-memory db.Router keyed by (database_ref, role). Route registers a DB; any other pair fails closed with ErrNoRoute,
// so a wrong-role or missing-pool route cannot silently succeed. EvictedRefs reports Evict calls.
type DBRouter struct {
	mu      sync.Mutex
	dbs     map[route]db.DB
	evicted []string
}

// Route registers the DB that For returns for the database_ref and role.
func (r *DBRouter) Route(ref string, role db.Role, d db.DB) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dbs == nil {
		r.dbs = map[route]db.DB{}
	}
	r.dbs[route{ref, role}] = d
}

func (r *DBRouter) For(_ context.Context, p tenancy.Placement, role db.Role) (db.DB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.dbs[route{p.DatabaseRef, role}]; ok {
		return d, nil
	}
	return nil, ErrNoRoute
}

func (r *DBRouter) Stats() []db.PoolStat { return nil }

func (r *DBRouter) Evict(ref string) {
	r.mu.Lock()
	r.evicted = append(r.evicted, ref)
	r.mu.Unlock()
}

// EvictedRefs returns a snapshot of the database_refs passed to Evict, in call order.
func (r *DBRouter) EvictedRefs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.evicted)
}
