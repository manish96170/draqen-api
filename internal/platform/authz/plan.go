package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrNotPlannable: dynamic atoms (field.* and workflow.transition.*) are not row predicates (01 4.4); use Can after row selection.
var ErrNotPlannable = errors.New("authz: dynamic atom has no row plan")

type plan struct {
	terms             []Term
	allowAll, denyAll bool
	clauses           int
}

func (p *plan) Trivial() (bool, bool) { return p.allowAll, p.denyAll }

func (p *plan) Clauses() int { return p.clauses }

// Terms returns a copy; callers cannot change the memoised plan.
func (p *plan) Terms() []Term {
	out := make([]Term, len(p.terms))
	for i, t := range p.terms {
		t.IDs = slices.Clone(t.IDs)
		t.Strs = slices.Clone(t.Strs)
		out[i] = t
	}
	return out
}

func denyAllPlan() *plan { return &plan{terms: []Term{{Kind: TermNone}}, denyAll: true} }

func allowAllPlan() *plan { return &plan{terms: []Term{{Kind: TermAll}}, allowAll: true, clauses: 1} }

// fingerprint covers everything of the credential that changes a plan, so memoised plans are never shared across credentials.
func fingerprint(a reqctx.Actor) string {
	sc := slices.Clone(a.Credential.Scopes)
	slices.Sort(sc)
	var tr []string
	for _, t := range a.Credential.TeamRestriction {
		tr = append(tr, t.String())
	}
	slices.Sort(tr)
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", a.Credential.Kind, a.ActorType, strings.Join(sc, ","), strings.Join(tr, ","), a.ViewAsID, a.OnBehalfOf)
}

func (e *engine) Plan(ctx context.Context, actor reqctx.Actor, atom string) (Plan, error) {
	if e.bad != nil {
		return nil, e.bad
	}
	r, known := e.newRun(ctx, actor, atom, Scope{})
	r.planning = true
	if !known {
		return denyAllPlan(), nil
	}
	if r.ref.fam != famStatic {
		return nil, ErrNotPlannable
	}
	return r.planFor()
}

func (r *run) planFor() (*plan, error) {
	d, stop, err := r.enter()
	if err != nil {
		return nil, err
	}
	if stop {
		if d.Allow {
			return allowAllPlan(), nil
		}
		return denyAllPlan(), nil
	}
	ep, err := r.epochs()
	if err != nil {
		return nil, err
	}
	now := r.e.d.Clock.Now()
	k := planKey{actorKey{r.actor.WorkspaceID, r.actor.UserID, ep}, r.atom, fingerprint(r.actor)}
	memo := ep.Roles != 0 && ep.Subject != 0 && r.depth == 0
	if memo {
		if p, ok := get(r.e.c, r.e.c.plans, k, now); ok {
			return p, nil
		}
	}
	g := r.e.c.gens(r.actor.WorkspaceID, r.actor.UserID)
	if err := r.loadAt(ep); err != nil {
		return nil, err
	}
	p, err := r.compile()
	if err == nil && memo && r.as.Epochs == ep {
		put(r.e.c, r.e.c.plans, maxActors, g, r.actor.WorkspaceID, r.actor.UserID, k, p, now)
	}
	return p, err
}
