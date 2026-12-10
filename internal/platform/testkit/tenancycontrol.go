package testkit

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var _ tenancy.ControlStore = (*ControlStore)(nil)

// ControlStore is an in-memory tenancy.ControlStore. Put registers or replaces a placement, SetDown makes every read fail with Err.
// Reads count in Reads. Like the SQL store it reports ErrUnknownTenant for a missing row and leaves deleted placements out of List.
type ControlStore struct {
	mu    sync.Mutex
	rows  map[uuid.UUID]tenancy.Placement
	down  error
	Reads int
}

func (s *ControlStore) Put(p tenancy.Placement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows == nil {
		s.rows = map[uuid.UUID]tenancy.Placement{}
	}
	s.rows[p.WorkspaceID] = clonePlacement(p)
}

// SetDown makes every later read return err; nil restores service.
func (s *ControlStore) SetDown(err error) {
	s.mu.Lock()
	s.down = err
	s.mu.Unlock()
}

func (s *ControlStore) find(match func(tenancy.Placement) bool) (tenancy.Placement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Reads++
	if s.down != nil {
		return tenancy.Placement{}, s.down
	}
	for _, p := range s.rows {
		if match(p) {
			return clonePlacement(p), nil
		}
	}
	return tenancy.Placement{}, tenancy.ErrUnknownTenant
}

func (s *ControlStore) ByID(_ context.Context, ws uuid.UUID) (tenancy.Placement, error) {
	return s.find(func(p tenancy.Placement) bool { return p.WorkspaceID == ws })
}

func (s *ControlStore) BySlug(_ context.Context, slug string) (tenancy.Placement, error) {
	return s.find(func(p tenancy.Placement) bool { return p.Slug == slug })
}

func (s *ControlStore) Limits(ctx context.Context, ws uuid.UUID) (tenancy.Limits, error) {
	p, err := s.ByID(ctx, ws)
	return p.Limits, err
}

func (s *ControlStore) List(_ context.Context, f tenancy.ListFilter) ([]tenancy.Placement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Reads++
	if s.down != nil {
		return nil, s.down
	}
	var out []tenancy.Placement
	for _, p := range s.rows {
		if p.Status == tenancy.StatusDeleted || (len(f.Status) > 0 && !slices.Contains(f.Status, p.Status)) ||
			(len(f.Ring) > 0 && !slices.Contains(f.Ring, p.Ring)) || (f.DatabaseRef != "" && f.DatabaseRef != p.DatabaseRef) {
			continue
		}
		out = append(out, clonePlacement(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}
