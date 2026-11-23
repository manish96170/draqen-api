package authz

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrExplainForbidden: the caller in ctx lacks authz.explain.self (own atoms) or authz.explain.any (another member's).
var ErrExplainForbidden = errors.New("authz: caller may not explain this decision")

// Steps closed list: the steps of 01 4.2 that can fire, in resolution order ("4.baseline" runs after "5.credential" here).
var Steps = []string{"1.gate", "2.entitlement", "2b.setting_gate", "3.ceiling", "5.credential", "4.baseline", "6.collect", "7.scope_match",
	"8.deny_wins", "9.allow", "10.open_default", "11.no_grant"}

// Reasons is the closed list of Decision.Reason values (F00 2.2).
var Reasons = []string{"ok", "user_suspended", "entitlement_required", "member_type_ceiling", "credential_scope", "explicit_deny", "no_grant",
	"setting_disabled", "workspace_inactive", "view_as_write_blocked"}

func (e *engine) Explain(ctx context.Context, target reqctx.Actor, atom string, res Scope) (Explanation, error) {
	caller, ok := reqctx.ActorFrom(ctx)
	if !ok {
		return Explanation{}, ErrExplainForbidden
	}
	need := "authz.explain.self"
	if caller.UserID != target.UserID || caller.WorkspaceID != target.WorkspaceID {
		need = "authz.explain.any"
	}
	d, _, err := e.decide(ctx, caller, need, Scope{})
	if err != nil {
		return Explanation{}, err
	}
	if !d.Allow {
		return Explanation{}, ErrExplainForbidden
	}
	td, r, err := e.decide(ctx, target, atom, res)
	if err != nil {
		return Explanation{}, err
	}
	if td.Matched == nil {
		td.Matched = []Match{}
	}
	return Explanation{Atom: atom, Decision: td, Steps: append([]string{}, r.steps...)}, nil
}
