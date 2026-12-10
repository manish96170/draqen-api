package authzcache

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Actor implements authz.SnapshotLoader. The result is a private copy; UserStatus is the value read now (it has no epoch). Only snapshots of
// active members are cached: a deny snapshot (suspended, removed, no row) is rebuilt every time, so a miss is never remembered.
func (l *Loader) Actor(ctx context.Context, q db.Querier, ws, user uuid.UUID) (*authz.ActorSnapshot, error) {
	share, ti, err := tenant(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	p, err := readProbe(ctx, q, ws, user)
	if err != nil {
		return nil, err
	}
	if err := notOlder(ti, user, p); err != nil {
		return nil, err
	}
	load := func(p probe) (*authz.ActorSnapshot, error) { return l.buildActor(ctx, q, ws, user, p, l.clk.Now()) }
	if !share || p.roles == 0 || p.subject == 0 {
		l.observe(KindActor, OpBypass, 0)
		s, after, err := stable(ctx, l, KindActor, q, ws, user, p, load)
		return overlayActor(s, after, err)
	}
	k := actorKey{ws, user, p.roles, p.subject}
	if s, ok := l.acC.get(k, l.clk.Now()); ok {
		l.observe(KindActor, OpHit, 0)
		return overlayActor(s, p, nil)
	}
	l.observe(KindActor, OpMiss, 0)
	s, shared, err := l.acFly.do(ctx, k, func() (*authz.ActorSnapshot, error) { return l.fillActor(ctx, q, ws, user, p, load) })
	if shared && err == nil {
		l.observe(KindActor, OpShared, 0)
	}
	return overlayActor(s, p, err)
}

func (l *Loader) fillActor(ctx context.Context, q db.Querier, ws, user uuid.UUID, p probe, load func(probe) (*authz.ActorSnapshot, error)) (*authz.ActorSnapshot, error) {
	if s, ok := l.acC.get(actorKey{ws, user, p.roles, p.subject}, l.clk.Now()); ok {
		return s, nil
	}
	began, gen := l.clk.Now(), l.acC.generation()
	s, after, err := stable(ctx, l, KindActor, q, ws, user, p, load)
	l.observe(KindActor, loadOp(err), l.clk.Now().Sub(began))
	if err != nil || s.Status != "active" {
		return s, err
	}
	exp := began.Add(l.ttl)
	if e := earliest(s); !e.IsZero() && e.Before(exp) {
		exp = e
	}
	if exp.After(l.clk.Now()) {
		if ev := l.acC.put(gen, actorKey{ws, user, after.roles, after.subject}, ws, user, s, exp); ev > 0 {
			l.observe(KindActor, OpEvict, 0)
		}
	}
	return s, nil
}

func overlayActor(s *authz.ActorSnapshot, p probe, err error) (*authz.ActorSnapshot, error) {
	if err != nil {
		return nil, err
	}
	c := cloneActor(s)
	c.UserStatus = p.userStatus
	return c, nil
}
