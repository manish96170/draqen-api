package releases

import (
	"context"
	"math"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Versions implements Service over a Store. Vis is the composer of the viewer predicate (RULE-30) and Events stages release.* events.
type Versions struct {
	Store  Store
	Events Events
	Vis    visibility.Composer
	// pageCap is set with WithPageCap; nil means DefaultPageCap.
	pageCap PageCap
}

var _ Service = (*Versions)(nil)

// ProgressPct is done over all, in percent with two decimals; 0 for an empty version.
func ProgressPct(c Counters) float64 {
	if c.Issues <= 0 {
		return 0
	}
	return math.Round(float64(c.Done)*10000/float64(c.Issues)) / 100
}

func actorOf(ctx context.Context) reqctx.Actor {
	a, _ := reqctx.ActorFrom(ctx)
	return a
}

// visible hides a version of a private team from a non-member (hidden equals absent, ADR-008). System actors and versions without a team
// pass; workspace and project versions follow the permission atoms, which the handler checks.
func (s *Versions) visible(ctx context.Context, q db.Querier, v Version) error {
	a := actorOf(ctx)
	if v.TeamID == nil || a.UserID == uuid.Nil {
		return nil
	}
	ok, err := s.Store.TeamVisible(ctx, q, v.WorkspaceID, a.UserID, *v.TeamID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// withLive replaces the stored counters by live counts under the viewer predicate when the stored ones may leak (RULE-30): the version
// holds a restricted issue, or the viewer is not an internal member.
func (s *Versions) withLive(ctx context.Context, q db.Querier, v Version) (Version, error) {
	a := actorOf(ctx)
	if a.UserID == uuid.Nil || (v.Counters.Restricted == 0 && a.MemberType == "internal") {
		return v, nil
	}
	c, err := s.Store.LiveCounts(ctx, q, s.Vis, a, v.ID)
	if err != nil {
		return Version{}, err
	}
	c.Restricted = v.Counters.Restricted
	v.Counters = c
	return v, nil
}

// Get returns one live version of the workspace; a version of an invisible team is not found.
func (s *Versions) Get(ctx context.Context, q db.Querier, id uuid.UUID) (Version, error) {
	v, err := s.Store.Get(ctx, q, actorOf(ctx).WorkspaceID, id)
	if err != nil {
		return Version{}, err
	}
	if err := s.visible(ctx, q, v); err != nil {
		return Version{}, err
	}
	return s.withLive(ctx, q, v)
}

// List pages the versions of the workspace that the caller may see.
func (s *Versions) List(ctx context.Context, q db.Querier, in ListQuery) (Page[Version], error) {
	a := actorOf(ctx)
	if a.UserID != uuid.Nil {
		u := a.UserID
		in.Viewer = &u
	}
	capN := s.capFor(ctx, q, a.WorkspaceID)
	if in.First == 0 {
		in.First = min(DefaultPageSize, capN)
	}
	if in.First > capN {
		return Page[Version]{}, ErrPageTooLarge
	}
	p, err := s.Store.List(ctx, q, a.WorkspaceID, in)
	if err != nil {
		return Page[Version]{}, err
	}
	for i, v := range p.Nodes {
		if p.Nodes[i], err = s.withLive(ctx, q, v); err != nil {
			return Page[Version]{}, err
		}
	}
	return p, nil
}

func newID() uuid.UUID { return ids.New() }
