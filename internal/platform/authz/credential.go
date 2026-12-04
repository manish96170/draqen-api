package authz

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var scopeRank = map[string]int{"read": 1, "write": 2, "admin": 3}

var scopedKinds = []string{"api_key", "oauth", "app_user", "share_link"}

var plainKinds = []string{"", "none", "session"}

// credential is step 5: key and grant scopes (admin covers write covers read), the team restriction, and the view-as read-only rule.
// An atom without a known api_scope needs "admin"; a scoped credential without a known scope covers nothing.
func (r *run) credential() (Decision, bool) {
	r.step("5.credential")
	if r.actor.Credential.ExpiredAt(r.e.d.Clock.Now()) {
		return r.deny("credential_expired"), true
	}
	need := scopeRank[r.info.APIScope]
	if need == 0 {
		need = scopeRank["admin"]
	}
	if r.actor.ViewAsID != uuid.Nil && need > scopeRank["read"] {
		return r.deny("view_as_write_blocked"), true
	}
	c := r.actor.Credential
	scoped := slices.Contains(scopedKinds, c.Kind)
	switch {
	case !scoped && !slices.Contains(plainKinds, c.Kind):
		return r.deny("credential_scope"), true
	case !scoped && slices.Contains([]reqctx.ActorType{"api_key", "app", "share_link"}, r.actor.ActorType):
		return r.deny("credential_scope"), true
	case !scoped:
		return Decision{}, false
	}
	have := 0
	for _, s := range c.Scopes {
		have = max(have, scopeRank[s])
	}
	if have < need {
		return r.deny("credential_scope"), true
	}
	if !r.planning && len(c.TeamRestriction) > 0 && (r.res.TeamID == uuid.Nil || !slices.Contains(c.TeamRestriction, r.res.TeamID)) {
		return r.deny("credential_scope"), true
	}
	return Decision{}, false
}

// sub resolves the same atom for another actor of this transaction (view-as admin, coarse atom of an open-by-default family).
func (r *run) sub(actor reqctx.Actor, atom string, res Scope) (Decision, error) {
	info, ref, ok := r.e.lookup(atom)
	if !ok || r.depth >= 2 {
		return r.deny("no_grant"), nil
	}
	c := &run{e: r.e, ctx: r.ctx, actor: actor, atom: atom, info: info, ref: ref, res: res, ti: r.ti, depth: r.depth + 1}
	if err := c.load(); err != nil {
		return Decision{}, err
	}
	d, err := c.layers()
	r.steps = append(r.steps, c.steps...)
	return d, err
}

// viewAsIntersect: the effective view is the intersection of the target's permissions and those of the admin (D-identity-3). The admin
// is Actor.OnBehalfOf; without one the intersection cannot be evaluated and the request is denied (owner question in the PR).
func (r *run) viewAsIntersect(d Decision) (Decision, error) {
	admin := r.actor.OnBehalfOf
	if admin == uuid.Nil || admin == r.actor.UserID {
		return r.deny("credential_scope"), nil
	}
	a := reqctx.Actor{WorkspaceID: r.actor.WorkspaceID, UserID: admin, MemberType: "internal", ActorType: "user", ActorID: admin}
	ad, err := r.sub(a, r.atom, r.res)
	if err != nil || !ad.Allow {
		return Decision{Reason: ad.Reason, Feature: ad.Feature, Setting: ad.Setting}, err
	}
	return d, nil
}
