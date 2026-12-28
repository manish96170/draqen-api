package groups

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Get reads one group (archived ones too). It needs group.read; a group of another workspace is ErrNotFound.
func (s *Service) Get(ctx context.Context, q db.Querier, id uuid.UUID) (Group, error) {
	a, err := tenant(ctx, q, false)
	if err != nil {
		return Group{}, err
	}
	if err := s.gate.Require(ctx, a, atomGroupRead, authz.Scope{}, false); err != nil {
		return Group{}, err
	}
	return s.store.Get(ctx, q, a.WorkspaceID, id, LockNone)
}

// List reads one keyset page, archived groups only with IncludeArchived. It needs group.read.
func (s *Service) List(ctx context.Context, q db.Querier, in ListQuery) (Page, error) {
	a, err := tenant(ctx, q, false)
	if err != nil {
		return Page{}, err
	}
	if err := s.gate.Require(ctx, a, atomGroupRead, authz.Scope{}, false); err != nil {
		return Page{}, err
	}
	if in.MemberType != "" {
		if _, err := cleanType(in.MemberType); err != nil {
			return Page{}, err
		}
	}
	n := clamp(in.Limit)
	rows, err := s.store.List(ctx, q, a.WorkspaceID, in, n+1)
	if err != nil {
		return Page{}, err
	}
	p := Page{Nodes: rows}
	if len(rows) > n {
		p.Nodes, p.HasNext = rows[:n], true
		last := p.Nodes[n-1]
		p.End = &Cursor{SortKey: last.SortKey, ID: last.ID}
	}
	return p, nil
}

// ListMembers reads one page of memberships ordered by user id. It needs group.read.
func (s *Service) ListMembers(ctx context.Context, q db.Querier, group uuid.UUID, after *uuid.UUID, limit int) (MemberPage, error) {
	a, err := tenant(ctx, q, false)
	if err != nil {
		return MemberPage{}, err
	}
	if err := s.gate.Require(ctx, a, atomGroupRead, authz.Scope{}, false); err != nil {
		return MemberPage{}, err
	}
	if _, err := s.store.Get(ctx, q, a.WorkspaceID, group, LockNone); err != nil {
		return MemberPage{}, err
	}
	n := clamp(limit)
	rows, err := s.store.ListMembers(ctx, q, a.WorkspaceID, group, after, n+1)
	if err != nil {
		return MemberPage{}, err
	}
	if len(rows) > n {
		return MemberPage{Nodes: rows[:n], HasNext: true}, nil
	}
	return MemberPage{Nodes: rows}, nil
}

func clamp(n int) int {
	switch {
	case n <= 0:
		return defaultPage
	case n > maxPage:
		return maxPage
	}
	return n
}
