package tenancy

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// get is the cache path of Resolve and BySlug: negative entry, fresh entry (limits refreshed on their own 15 s clock), one shared fetch,
// then fail-static on a control-plane error.
func (r *PlacementResolver) get(ctx context.Context, ws uuid.UUID, slug string) (Placement, error) {
	now := r.o.Clock.Now()
	if r.c.isNegative(ws, slug, now) {
		return Placement{}, ErrUnknownTenant
	}
	e, ok := r.c.lookup(ws, slug)
	if ok && now.Before(e.expires) {
		if now.Before(e.limitsExp) {
			return e.p, nil
		}
		return r.refreshLimits(ctx, e, now), nil
	}
	key := "id:" + ws.String()
	if ws == uuid.Nil {
		key = "slug:" + slug
	}
	v, err, _ := r.sf.Do(key, func() (any, error) { return r.fetch(ctx, ws, slug) })
	if err == nil {
		return v.(Placement), nil
	}
	if !errors.Is(err, ErrUnknownTenant) && serveStale(e, ok, now, r.o.StaleIfError) {
		return e.p, nil
	}
	return Placement{}, err
}

func (r *PlacementResolver) fetch(ctx context.Context, ws uuid.UUID, slug string) (Placement, error) {
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.o.FetchTimeout)
	defer cancel()
	gen := r.c.generation()
	var p Placement
	var err error
	if ws != uuid.Nil {
		p, err = r.store.ByID(fctx, ws)
	} else {
		p, err = r.store.BySlug(fctx, slug)
	}
	now := r.o.Clock.Now()
	switch {
	case err == nil && !hidden(p.Status):
		jitter := 1 + r.o.JitterPct*(2*r.o.Jitter()-1)
		r.c.put(p, gen, now, now.Add(time.Duration(float64(r.o.TTL)*jitter)), now.Add(r.o.LimitsTTL))
		return clonePlacement(p), nil
	case err == nil || errors.Is(err, ErrUnknownTenant):
		r.c.putNegative(ws, slug, gen, now.Add(r.o.NegativeTTL))
		return Placement{}, ErrUnknownTenant
	}
	return Placement{}, errors.Join(ErrControlUnavailable, err)
}

// refreshLimits reloads tenant_limits only. On a failure the cached limits stay (fail-static) and the next try is one second away.
func (r *PlacementResolver) refreshLimits(ctx context.Context, e entry, now time.Time) Placement {
	_, err, _ := r.sf.Do("lim:"+e.p.WorkspaceID.String(), func() (any, error) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.o.FetchTimeout)
		defer cancel()
		l, err := r.store.Limits(fctx, e.p.WorkspaceID)
		if err == nil {
			r.c.setLimits(e.p.WorkspaceID, l, now.Add(r.o.LimitsTTL))
		}
		return l, err
	})
	if err != nil {
		r.c.extendLimits(e.p.WorkspaceID, now.Add(time.Second))
	}
	if cur, ok := r.c.lookup(e.p.WorkspaceID, ""); ok {
		return cur.p
	}
	return e.p
}
