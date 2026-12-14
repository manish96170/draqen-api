package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// pick is the edge whose ACL applies (RULE-9): the exact edge when it is restricted, else the wildcard edge when it is restricted, else the
// exact edge, else the wildcard edge (an open edge can still carry deny rows). nil means no enabled edge.
func pick(exact, wild *Edge) *Edge {
	switch {
	case exact != nil && exact.Restricted:
		return exact
	case wild != nil && wild.Restricted:
		return wild
	case exact != nil:
		return exact
	}
	return wild
}

// effective is RULE-9: NOT(any matching deny) AND (open OR any matching allow). A restricted edge with no allow row denies everyone
// (RULE-11 stops it at publish; at runtime it fails closed).
func effective(e *Edge, h Holdings) bool {
	if e == nil {
		return true
	}
	allowed := !e.Restricted
	for _, s := range e.Subjects {
		if !h.holds(s) {
			continue
		}
		if s.Effect == "deny" {
			return false
		}
		allowed = true
	}
	return allowed
}

func needsHoldings(e *Edge) bool { return e != nil && (e.Restricted || len(e.Subjects) > 0) }

// isSystem: system actors are not bound by the edge ACL or the strict map (status deletion, rebind and other platform jobs move issues through
// the normal write path; OPEN item of the PR).
func isSystem(a reqctx.Actor) bool { return a.ActorType == reqctx.ActorType("system") }

// effectiveUser is the user the ACL is judged for: the run_as user of a rule, git or macro change (RULE-18), else the actor.
func effectiveUser(a reqctx.Actor, runAs uuid.UUID) uuid.UUID {
	if runAs != uuid.Nil {
		return runAs
	}
	return a.UserID
}

func (s *Service) holdings(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (Holdings, error) {
	if user == uuid.Nil {
		return Holdings{}, nil
	}
	return s.d.Holdings.Holdings(ctx, q, ws, user, team)
}

// TransitionAllowed is the AclReader of 01 (authz step 10, atom workflow.transition.<from>.<to>): the edge ACL only. It does not read the mode,
// the coarse atom issue.transition (RULE-13: 01 checks it before F06) or gates. No edge and no rows is open.
func (s *Service) TransitionAllowed(ctx context.Context, q db.Querier, actor reqctx.Actor, team, workflow uuid.UUID, from *uuid.UUID, to uuid.UUID) (bool, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return false, err
	}
	if isSystem(actor) {
		return true, nil
	}
	v, err := s.view(ctx, q, ws)
	if err != nil {
		return false, err
	}
	snap, err := s.snapshot(ctx, q, v, workflow)
	if err != nil {
		return false, err
	}
	var exact *Edge
	if from != nil {
		exact = snap.Exact(*from, to)
	}
	e := pick(exact, snap.Wildcard(to))
	if !needsHoldings(e) {
		return true, nil
	}
	h, err := s.holdings(ctx, q, ws, actor.UserID, team)
	if err != nil {
		return false, err
	}
	return effective(e, h), nil
}
