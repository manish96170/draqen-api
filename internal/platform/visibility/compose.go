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
		return denied(false), nil
	}
	p, err := buildPred(plan.Terms(), spec, req.PinTeam)
	if err != nil {
		return Composed{}, err
	}
	if p.none {
		return denied(req.PinTeam != uuid.Nil), nil
	}
	ac, err := c.actorCtx(ctx, q, ti, req.Actor)
	if err != nil {
		return Composed{}, err
	}
	sh := &shared{spec: spec, pred: p, sets: &sets{}, clk: c.clk}
	if err := c.plan(ctx, q, req, plan.Clauses(), ac, sh); err != nil {
		return Composed{}, err
	}
	out, err := c.layers(context.WithValue(ctx, sharedKey{}, sh), q, req, ac, sh)
	if err != nil || spec.IssueFK == "" {
		return out, err
	}
	return c.withParent(ctx, q, req, spec, out)
}

// withParent ANDs the fully composed predicate of the parent issue onto a child entity (comments): a child is never visible when its
// issue is not, whatever the child's own permission says (one-visibility rule, ADR-008).
func (c *composer) withParent(ctx context.Context, q db.Querier, req Request, spec Spec, out Composed) (Composed, error) {
	is, ok := c.reg.Get("issue")
	if !ok || is.IssueFK != "" {
		return Composed{}, ErrLayerMissing
	}
	par, err := c.Compose(ctx, q, Request{Actor: req.Actor, Atom: is.Atom, Entity: "issue", Alias: "pi", Mode: req.Mode,
		AdminConsole: req.AdminConsole, PinTeam: req.PinTeam})
	if err != nil {
		return Composed{}, err
	}
	if par.DenyAll() {
		return denied(false), nil
	}
	where, fk, tbl := par.pred, req.Alias+"."+spec.IssueFK, is.Table
	out.pred = Predicate{core: sqlb.And(out.pred.core, frag(func(b *sqlb.Builder) string {
		return fk + " IN (SELECT pi.id FROM " + tbl + " pi WHERE " + where.Write(b) + ")"
	}))}
	return out, nil
}

func (c *composer) layers(ctx context.Context, q db.Querier, req Request, ac *ActorContext, sh *shared) (Composed, error) {
	var applied []Layer
	override := ""
	parts := []sqlb.Fragment{baseFrag(sh.spec, req)}
	for _, l := range layerOrder {
		ps := c.providers(l, req.Entity)
		if len(ps) == 0 && required(l, sh.spec) {
			return Composed{}, ErrLayerMissing
		}
		if len(ps) > 0 {
			applied = append(applied, l)
		}
		for _, p := range ps {
			for i, sn := range layerSnaps(ac, l) {
				f, m, err := p.Fragment(ctx, q, req, cloneSnap(sn))
				if err != nil {
					return Composed{}, err
				}
				if isNil(f) && !m.Trivial {
					return Composed{}, ErrLayerBroken
				}
				if !isNil(f) {
					parts = append(parts, f)
				}
				if l == L1bSecurity && i == 0 {
					override = m.ViaOverrideColumn
				}
			}
		}
	}
	if err := sh.sets.flush(ctx, q, req.Actor.WorkspaceID); err != nil {
		return Composed{}, err
	}
	if err := teamLayerGuard(sh.spec, ac, applied); err != nil {
		return Composed{}, err
	}
	return newComposed(sqlb.And(parts...), applied, override), nil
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
