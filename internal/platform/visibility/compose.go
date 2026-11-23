package visibility

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func (c *composer) Compose(ctx context.Context, q db.Querier, req Request) (Composed, error) {
	if c.bad != nil {
		return Composed{}, c.bad
	}
	spec, ti, err := c.check(ctx, q, req)
	if err != nil {
		return Composed{}, err
	}
	plan, err := c.a.Plan(ctx, req.Actor, req.Atom)
	if err != nil {
		return Composed{}, err
	}
	if isNil(plan) {
		return Composed{}, ErrBadPlan
	}
	if _, deny := plan.Trivial(); deny {
		return Composed{Where: lit("FALSE"), DenyAll: true}, nil
	}
	p, err := buildPred(plan.Terms(), spec, req.PinTeam)
	if err != nil {
		return Composed{}, err
	}
	if p.none {
		return Composed{Where: lit("FALSE"), DenyAll: req.PinTeam == uuid.Nil}, nil
	}
	ac, err := c.actorCtx(ctx, q, ti, req.Actor)
	if err != nil {
		return Composed{}, err
	}
	sh := &shared{spec: spec, pred: p, sets: &sets{}, clk: c.clk}
	if err := c.plan(ctx, q, req, plan.Clauses(), ac, sh); err != nil {
		return Composed{}, err
	}
	return c.layers(context.WithValue(ctx, sharedKey{}, sh), q, req, ac, sh)
}

func (c *composer) layers(ctx context.Context, q db.Querier, req Request, ac *ActorContext, sh *shared) (Composed, error) {
	out := Composed{}
	parts := []sqlb.Fragment{baseFrag(sh.spec, req)}
	for _, l := range layerOrder {
		ps := c.providers(l, req.Entity)
		if len(ps) == 0 && required(l, sh.spec) {
			return Composed{}, ErrLayerMissing
		}
		for _, p := range ps {
			f, m, err := p.Fragment(ctx, q, req, cloneSnap(ac.Snap))
			if err != nil {
				return Composed{}, err
			}
			if isNil(f) && !m.Trivial {
				return Composed{}, ErrLayerBroken
			}
			if !isNil(f) {
				parts = append(parts, f)
			}
			if l == L1bSecurity {
				out.OverrideCol = m.ViaOverrideColumn
			}
		}
	}
	if err := sh.sets.flush(ctx, q, req.Actor.WorkspaceID); err != nil {
		return Composed{}, err
	}
	out.Where = sqlb.And(parts...)
	return out, nil
}

func (c *composer) nextTemp() string { return "_vis_" + strconv.FormatUint(tempSeq.Add(1), 10) }

func (c *composer) canonicalL1(e Entity) bool {
	for _, p := range c.providers(L1Teams, e) {
		if _, ok := p.(l1); ok {
			return true
		}
	}
	return false
}
