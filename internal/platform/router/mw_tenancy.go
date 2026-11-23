package router

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// TenancyOptions: SuspendedOK lists the operation ids that stay reachable in a workspace whose status is not active (health and the billing
// read paths of F00 2.2; the route table has no flag for them, so the boot code names them).
type TenancyOptions struct{ SuspendedOK []string }

var memberTypes = map[reqctx.MemberType]bool{"internal": true, "customer": true, "guest": true}

func reason(code apperr.Code, r string) *apperr.Error {
	e := apperr.New(code, "")
	e.Extensions = map[string]any{"reason": r}
	return e
}

func tenancyErr(err error) error {
	switch {
	case errors.Is(err, tenancy.ErrWorkspaceRequired):
		return apperr.Validation(apperr.FieldError{Path: "X-Draqen-Workspace", Code: "workspace_required", Message: "A workspace is required."})
	case errors.Is(err, tenancy.ErrWorkspaceMismatch):
		return reason(apperr.CodeForbidden, "workspace_mismatch")
	case errors.Is(err, tenancy.ErrForbidden), errors.Is(err, tenancy.ErrWorkspaceNotFound), errors.Is(err, tenancy.ErrNotMember):
		return apperr.New(apperr.CodeForbidden, "")
	}
	return apperr.New(apperr.CodeServiceUnavailable, "")
}

// TenancyMW (7) resolves the workspace and member of every non-public, non-signed route and fills Actor.WorkspaceID and MemberType. It
// re-checks what the resolver returned (identity of workspace and member, token workspace) and re-checks the member (active, unexpired, closed type) and
// refuses a workspace that is not active; only a suspended one is reachable, and only on a listed operation (deleted and pending states never). Instance routes need the instance realm and carry no workspace (the header is ignored); the instance realm is
// refused everywhere else. A request that reaches it without a principal is a 401 (AuthMW missing). A nil resolver is a boot error.
func TenancyMW(d Deps, t tenancy.Middleware, o TenancyOptions) (Middleware, error) {
	if isNil(t) {
		return nil, errors.New("router: TenancyMW needs a tenancy.Middleware")
	}
	clk := d.Clock
	if isNil(clk) {
		clk = clock.System()
	}
	ok := map[string]bool{}
	for _, id := range o.SuspendedOK {
		ok[id] = true
	}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			deny := func(err error) (*Response, error) { return problemResponse(d, r, err), nil }
			if r.Route == nil {
				return deny(apperr.New(apperr.CodeInternal, ""))
			}
			if r.Route.Auth == "public" || r.Route.Auth == "signed" {
				return next(ctx, r)
			}
			p, has := principalFrom(ctx)
			switch {
			case !has:
				return deny(apperr.New(apperr.CodeUnauthenticated, ""))
			case (r.Route.Auth == "instance") != (p.Realm == "instance"):
				return deny(apperr.New(apperr.CodeForbidden, ""))
			case r.Route.Auth == "instance":
				r.Actor.WorkspaceID = uuid.Nil
				return next(context.WithValue(reqctx.WithActor(ctx, r.Actor), tenantKey{}, true), r)
			}
			res, err := t.Resolve(ctx, p, r.Header.Get("X-Draqen-Workspace"))
			w, m := res.Workspace, res.Member
			switch {
			case err != nil:
				return deny(tenancyErr(err))
			case w.ID == uuid.Nil || m.UserID != p.UserID || m.WorkspaceID != w.ID || m.Status != "active" || !memberTypes[m.MemberType] ||
				(m.ExpiresAt != nil && !m.ExpiresAt.After(clk.Now())):
				return deny(apperr.New(apperr.CodeForbidden, ""))
			case p.Credential.Kind != "session" && w.ID != p.ActiveWorkspaceID:
				return deny(reason(apperr.CodeForbidden, "workspace_mismatch"))
			case w.Status == "suspended" && !ok[r.Route.OperationID]:
				return deny(reason(apperr.CodeForbidden, "workspace_suspended"))
			case w.Status != "active" && w.Status != "suspended":
				return deny(reason(apperr.CodeForbidden, "workspace_inactive"))
			}
			r.Actor.WorkspaceID, r.Actor.MemberType = w.ID, m.MemberType
			return next(context.WithValue(reqctx.WithActor(ctx, r.Actor), tenantKey{}, true), r)
		}
	}, nil
}
