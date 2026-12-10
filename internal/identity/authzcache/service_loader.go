package authzcache

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Loader is the identity implementation of authz.SnapshotLoader.
type Loader struct {
	cfg    Config
	clk    clock.Clock
	wsC    *lru[wsKey, *authz.WorkspaceSnapshot]
	acC    *lru[actorKey, *authz.ActorSnapshot]
	wsFly  flight[wsKey, *authz.WorkspaceSnapshot]
	acFly  flight[actorKey, *authz.ActorSnapshot]
	ttl    time.Duration
	events Metrics
}

var _ authz.SnapshotLoader = (*Loader)(nil)

// New builds a Loader. A Config without a Clock is an error (cache expiry and assignment cut-off need one).
func New(cfg Config) (*Loader, error) {
	if cfg.Clock == nil {
		return nil, errors.New("authzcache: Config.Clock is required")
	}
	if cfg.MaxWorkspaces < 0 || cfg.MaxActors < 0 {
		return nil, errors.New("authzcache: cache bounds must not be negative")
	}
	if cfg.MaxWorkspaces == 0 {
		cfg.MaxWorkspaces = defaultWorkspaces
	}
	if cfg.MaxActors == 0 {
		cfg.MaxActors = defaultActors
	}
	return &Loader{cfg: cfg, clk: cfg.Clock, ttl: cfg.ttl(), events: cfg.Metrics,
		wsC: newLRU[wsKey, *authz.WorkspaceSnapshot](cfg.MaxWorkspaces), acC: newLRU[actorKey, *authz.ActorSnapshot](cfg.MaxActors)}, nil
}

func (l *Loader) observe(kind, op string, d time.Duration) {
	if l.events != nil {
		l.events.Observe(Event{Kind: kind, Op: op, Elapsed: d})
	}
}

// Invalidate drops every cached snapshot of ws and discards loads that began earlier (roles_epoch bump events of F02-04).
func (l *Loader) Invalidate(ws uuid.UUID) { l.wsC.drop(ws, uuid.Nil); l.acC.drop(ws, uuid.Nil) }

// InvalidateActor drops the cached snapshots of one member (authz_epoch bump events).
func (l *Loader) InvalidateActor(ws, user uuid.UUID) { l.acC.drop(ws, user) }

// Workspace implements authz.SnapshotLoader. The result is a private copy.
func (l *Loader) Workspace(ctx context.Context, q db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	share, ti, err := tenant(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	p, err := readProbe(ctx, q, ws, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if err := notOlder(ti, uuid.Nil, p); err != nil {
		return nil, err
	}
	load := func(p probe) (*authz.WorkspaceSnapshot, error) { return l.buildWorkspace(ctx, q, ws, p) }
	if !share || p.roles == 0 {
		l.observe(KindWorkspace, OpBypass, 0)
		s, after, err := stable(ctx, l, KindWorkspace, q, ws, uuid.Nil, p, load)
		return overlayWorkspace(s, after, err)
	}
	k := wsKey{ws, p.roles}
	if s, ok := l.wsC.get(k, l.clk.Now()); ok {
		l.observe(KindWorkspace, OpHit, 0)
		return overlayWorkspace(s, p, nil)
	}
	l.observe(KindWorkspace, OpMiss, 0)
	s, shared, err := l.wsFly.do(ctx, k, func() (*authz.WorkspaceSnapshot, error) { return l.fillWorkspace(ctx, q, ws, p, load) })
	if shared && err == nil {
		l.observe(KindWorkspace, OpShared, 0)
	}
	return overlayWorkspace(s, p, err)
}

func (l *Loader) fillWorkspace(ctx context.Context, q db.Querier, ws uuid.UUID, p probe, load func(probe) (*authz.WorkspaceSnapshot, error)) (*authz.WorkspaceSnapshot, error) {
	if s, ok := l.wsC.get(wsKey{ws, p.roles}, l.clk.Now()); ok { // a load that finished while this caller was on its way
		return s, nil
	}
	began, gen := l.clk.Now(), l.wsC.generation()
	s, after, err := stable(ctx, l, KindWorkspace, q, ws, uuid.Nil, p, load)
	l.observe(KindWorkspace, loadOp(err), l.clk.Now().Sub(began))
	if err != nil {
		return nil, err
	}
	if ev := l.wsC.put(gen, wsKey{ws, after.roles}, ws, uuid.Nil, s, began.Add(l.ttl)); ev > 0 {
		l.observe(KindWorkspace, OpEvict, 0)
	}
	return s, nil
}

func loadOp(err error) string {
	if err != nil {
		return OpLoadError
	}
	return OpLoad
}

// overlayWorkspace hands out a private copy carrying the workspace status read now (the status has no epoch).
func overlayWorkspace(s *authz.WorkspaceSnapshot, p probe, err error) (*authz.WorkspaceSnapshot, error) {
	if err != nil {
		return nil, err
	}
	c := cloneWorkspace(s)
	c.Status = p.wsStatus
	return c, nil
}
