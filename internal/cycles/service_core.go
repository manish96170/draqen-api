package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Atoms of the cycle operations (contract/planning-cycles.yaml, F11 section 6).
const (
	atomCycleRead     = "cycle.read"
	atomCycleManage   = "cycle.manage"
	atomCycleComplete = "cycle.complete"
)

// Cycles implements Service over a Store. Gate decides the permission atoms (it is mandatory: there is no service path without it), Vis is the
// composer of the viewer predicate (RULE-30), Events stages cycle.* events and Policy resolves the team settings.
type Cycles struct {
	db       db.DB
	store    Store
	events   Events
	gate     authz.Authorizer
	vis      visibility.Composer
	policy   Policy
	pageCap  PageCap
	comps    Completions
	mover    IssueMover
	enq      RolloverEnqueuer
	capStore CapacityStore
	capSet   CapacitySetting
}

var _ Service = (*Cycles)(nil)

// New builds the service; every collaborator is required.
func New(h db.DB, st Store, ev Events, gate authz.Authorizer, vis visibility.Composer, pol Policy) (*Cycles, error) {
	if h == nil || st == nil || ev == nil || gate == nil || vis == nil || pol == nil {
		return nil, ErrBadDeps
	}
	return &Cycles{db: h, store: st, events: ev, gate: gate, vis: vis, policy: pol}, nil
}

func actorOf(ctx context.Context) (reqctx.Actor, error) {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok || a.WorkspaceID == uuid.Nil {
		return reqctx.Actor{}, ErrNoActor
	}
	return a, nil
}

// The service methods call s.gate.Require directly (no wrapper: the lock-order lint follows a bounded call depth). The gate writes an audit row on a
// denial (step 6), so callers run their domain reads and row locks first, in the caller's transaction.

// visible hides a cycle of a private team from a non-member (hidden equals absent, ADR-008). System actors pass.
func (s *Cycles) visible(ctx context.Context, q db.Querier, a reqctx.Actor, team uuid.UUID) error {
	if a.UserID == uuid.Nil {
		return nil
	}
	ok, err := s.store.TeamVisible(ctx, q, a.WorkspaceID, a.UserID, team)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// withLive replaces the stored counters by live counts under the viewer predicate when the stored ones may leak (RULE-30): the cycle holds a
// restricted issue, or the viewer is not an internal member.
func (s *Cycles) withLive(ctx context.Context, q db.Querier, a reqctx.Actor, c Cycle) (Cycle, error) {
	if a.UserID == uuid.Nil || (c.Counters.Restricted == 0 && a.MemberType == "internal") {
		return c, nil
	}
	n, err := s.store.LiveCounts(ctx, q, s.vis, a, c)
	if err != nil {
		return Cycle{}, err
	}
	n.Restricted = c.Counters.Restricted
	c.Counters = n
	return c, nil
}

// Get returns one live cycle of the workspace; a cycle of an invisible team is not found. The domain reads (the live counts may fill a visibility temp
// table) come before the permission check, whose denial writes an audit row: lock order step 5 before step 6 (data-model/02 3.1). A denied caller gets
// the error and never the cycle.
func (s *Cycles) Get(ctx context.Context, q db.Querier, id uuid.UUID) (Cycle, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return Cycle{}, err
	}
	c, err := s.store.Get(ctx, q, a.WorkspaceID, id)
	if err != nil {
		return Cycle{}, err
	}
	if err := s.visible(ctx, q, a, c.TeamID); err != nil {
		return Cycle{}, err
	}
	c, err = s.withLive(ctx, q, a, c)
	if err != nil {
		return Cycle{}, err
	}
	if err := s.gate.Require(ctx, a, atomCycleRead, authz.Scope{TeamID: c.TeamID}, true); err != nil {
		return Cycle{}, err
	}
	return c, nil
}

// List pages the cycles of one team the caller may see; the order of reads and the check is that of Get.
func (s *Cycles) List(ctx context.Context, q db.Querier, in ListQuery) (Page[Cycle], error) {
	a, err := actorOf(ctx)
	if err != nil {
		return Page[Cycle]{}, err
	}
	if err := s.visible(ctx, q, a, in.TeamID); err != nil {
		return Page[Cycle]{}, err
	}
	capN := s.capFor(ctx, q, a.WorkspaceID)
	if in.First == 0 {
		in.First = min(DefaultPageSize, capN)
	}
	if in.First > capN {
		return Page[Cycle]{}, ErrPageTooLarge
	}
	p, err := s.store.List(ctx, q, a.WorkspaceID, in)
	if err != nil {
		return Page[Cycle]{}, err
	}
	for i, c := range p.Nodes {
		if p.Nodes[i], err = s.withLive(ctx, q, a, c); err != nil {
			return Page[Cycle]{}, err
		}
	}
	if err := s.gate.Require(ctx, a, atomCycleRead, authz.Scope{TeamID: in.TeamID}, true); err != nil {
		return Page[Cycle]{}, err
	}
	return p, nil
}

func newID() uuid.UUID { return ids.New() }
