package visibility

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// shared is what the canonical providers read from the Compose context: they only run inside Compose, never on their own.
type shared struct {
	spec Spec
	pred pred
	team teamClause
	sets *sets
	clk  clock.Clock
}

type sharedKey struct{}

func sharedFrom(ctx context.Context) (*shared, error) {
	if sh, ok := ctx.Value(sharedKey{}).(*shared); ok && sh != nil {
		return sh, nil
	}
	return nil, ErrNoShared
}

func cloneSnap(s *authz.ActorSnapshot) *authz.ActorSnapshot {
	c := *s
	c.Assignments = slices.Clone(s.Assignments)
	c.GroupIDs = slices.Clone(s.GroupIDs)
	return &c
}

func (c *composer) check(ctx context.Context, q db.Querier, r Request) (Spec, db.TxInfo, error) {
	a := r.Actor
	switch {
	case isNil(q) || a.WorkspaceID == uuid.Nil || !ident.MatchString(r.Alias):
		return Spec{}, db.TxInfo{}, ErrInvalidRequest
	case a.IsSystem():
		return Spec{}, db.TxInfo{}, ErrSystemActor
	case a.UserID == uuid.Nil || (a.ViewAsID != uuid.Nil && (a.OnBehalfOf == uuid.Nil || a.OnBehalfOf == a.UserID)):
		return Spec{}, db.TxInfo{}, ErrInvalidRequest
	}
	switch r.Mode {
	case List, Get, Count, Search, Export, FanOut:
	default:
		return Spec{}, db.TxInfo{}, ErrInvalidRequest
	}
	s, ok := c.reg.Get(r.Entity)
	if !ok || (r.Atom != s.Atom && (s.InternalAtom == "" || r.Atom != s.InternalAtom)) || (r.AdminConsole && s.Security) ||
		(r.PinTeam != uuid.Nil && !hasCol(s, authz.ColTeam)) {
		return Spec{}, db.TxInfo{}, ErrInvalidRequest
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok {
		return Spec{}, ti, ErrNoTx
	}
	if ti.Workspace != a.WorkspaceID {
		return Spec{}, ti, ErrInvalidRequest
	}
	return s, ti, checkTx(ti, q)
}

// actorCtx serves the memo for the epoch pair of the transaction; a view-as request is never memoised and sees the intersection of the
// teams of the target and of the admin acting for it.
func (c *composer) actorCtx(ctx context.Context, q db.Querier, ti db.TxInfo, a reqctx.Actor) (*ActorContext, error) {
	if a.ViewAsID != uuid.Nil {
		t, err := c.load(ctx, q, a.WorkspaceID, a.UserID)
		if err != nil {
			return nil, err
		}
		ad, err := c.load(ctx, q, a.WorkspaceID, a.OnBehalfOf)
		if err != nil {
			return nil, err
		}
		if !isStaff(ad.Snap.MemberType) {
			return nil, ErrInvalidRequest
		}
		t.Visible = intersect(t.Visible, ad.Visible)
		t.Admin = ad
		return t, nil
	}
	ep := ti.Epochs
	if !ti.Cacheable() {
		ep = reqctx.Epochs{} // uncommitted access changes of a writing transaction never enter or leave the shared memo (F00-U66)
	} else if a.UserID != ti.User {
		var err error
		if ep, err = c.loader.Epochs(ctx, q, a.WorkspaceID, a.UserID); err != nil {
			return nil, err
		}
	}
	k, now := memoKey{a.WorkspaceID, a.UserID, ep}, c.clk.Now()
	v, gen, ok := c.memo.get(k, now)
	if ok {
		return v, nil
	}
	v, err := c.load(ctx, q, a.WorkspaceID, a.UserID)
	if err != nil {
		return nil, err
	}
	c.memo.put(k, v, gen, now)
	return v, nil
}

func (c *composer) plan(ctx context.Context, q db.Querier, req Request, clauses int, ac *ActorContext, sh *shared) error {
	tac := ac
	if ac.Admin != nil && !isStaff(ac.Snap.MemberType) {
		tac = &ActorContext{Snap: ac.Snap, Visible: ac.Admin.Visible, All: ac.Admin.All}
	}
	if (isStaff(ac.Snap.MemberType) || ac.Admin != nil) && hasCol(sh.spec, authz.ColTeam) {
		all := false
		if req.AdminConsole && ac.Admin == nil {
			d, err := c.a.Can(ctx, req.Actor, "team.private.view_all", authz.Scope{})
			if err != nil {
				return err
			}
			all = d.Allow
		}
		sh.team = planTeams(tac, sh.pred, req.PinTeam, all)
		if sh.team.kind == teamSet && c.canonicalL1(req.Entity) {
			if sh.pred = sh.pred.assume(sh.team.ids); sh.pred.none {
				sh.team = teamClause{kind: teamFalse}
			}
		}
	}
	sizes := []int{len(sh.team.ids)}
	for _, g := range append(slices.Clone(sh.pred.allow), sh.pred.deny...) {
		for _, t := range g {
			sizes = append(sizes, len(t.IDs))
		}
	}
	if needsDegrade(clauses, sizes...) {
		if !canTemp(q) {
			return ErrNoTemp
		}
		sh.sets.degraded, sh.sets.name = true, c.nextTemp()
	}
	return nil
}

func baseFrag(s Spec, r Request) sqlb.Fragment {
	ws, al := r.Actor.WorkspaceID.String(), r.Alias
	external := s.VisCol != "" && r.Atom != s.InternalAtom
	return frag(func(b *sqlb.Builder) string {
		out := al + ".workspace_id = " + b.Arg(ws) + "::uuid AND " + al + ".deleted_at IS NULL"
		if external {
			out += " AND " + al + "." + s.VisCol + " = 'external'"
		}
		return out
	})
}

// layerSnaps is the snapshots a layer provider runs for: the target, and for a view-as request also the admin on the layers whose
// restriction belongs to the principal itself (security levels and organisation).
func layerSnaps(ac *ActorContext, l Layer) []*authz.ActorSnapshot {
	if ac.Admin != nil && (l == L1bSecurity || l == L1cOrg) {
		return []*authz.ActorSnapshot{ac.Snap, ac.Admin.Snap}
	}
	return []*authz.ActorSnapshot{ac.Snap}
}
