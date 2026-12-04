package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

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
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", a.Credential.Kind, a.ActorType, strings.Join(sc, ","), strings.Join(tr, ","), a.ViewAsID, a.OnBehalfOf) + expiryKey(a.Credential)
}

func (e *engine) Plan(ctx context.Context, actor reqctx.Actor, atom string) (Plan, error) {
	if e.bad != nil {
		return nil, e.bad
	}
	r, known := e.newRun(ctx, actor, atom, Scope{})
	r.planning = true
	if err := r.txGuard(); err != nil {
		return nil, err
	}
	if !known {
		return denyAllPlan(), nil
	}
	if r.ref.fam != famStatic {
		return nil, ErrNotPlannable
	}
	return r.planFor()
}

func (r *run) planFor() (*plan, error) {
	d, stop, err := r.enterLive()
	if err != nil {
		return nil, err
	}
	if stop {
		if d = r.live(d); d.Allow {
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
	// A view-as plan depends on a second principal's epochs and is never memoised; every hit re-checks the entitlement, which has no epoch.
	memo := ep.Roles != 0 && ep.Subject != 0 && r.depth == 0 && r.actor.ViewAsID == uuid.Nil
	if memo {
		if p, ok := get(r.e.c, r.e.c.plans, k, now); ok {
			if f := r.info.Entitlement; f != "" && !r.e.d.Entitlements.Has(r.ctx, r.actor.WorkspaceID, f) {
				return denyAllPlan(), nil
			}
			if r.credExpired() {
				return denyAllPlan(), nil
			}
			return p, nil
		}
	}
	g := r.e.c.gens(r.actor.WorkspaceID, r.actor.UserID)
	if err := r.loadAt(ep); err != nil {
		return nil, err
	}
	p, err := r.compile()
	if err != nil {
		return p, err
	}
	// The insertion may block on the cache lock, so the credential is read again after it, and an expired plan is not stored.
	if memo && r.as.Epochs == ep && !r.credExpired() {
		putUntil(r.e.c, r.e.c.plans, maxActors, g, r.actor.WorkspaceID, r.actor.UserID, k, p, now, r.planUntil())
	}
	if r.credExpired() {
		return denyAllPlan(), nil
	}
	return p, nil
}

// firstExpiry is the earliest expiry among the membership and the assignments (elevations, share-like grants) a memoised plan rests on.
func (r *run) firstExpiry() time.Time {
	var first time.Time
	note := func(t *time.Time) {
		if t != nil && (first.IsZero() || t.Before(first)) {
			first = *t
		}
	}
	note(r.as.ExpiresAt)
	for _, a := range r.as.Assignments {
		note(a.ExpiresAt)
	}
	return first
}
