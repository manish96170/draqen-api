package router

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// TenancyOptions: SuspendedOK lists the operation ids that stay reachable in a workspace whose status is not active (health and the billing
// read paths of F00 2.2; the route table has no flag for them, so the boot code names them).
type TenancyOptions struct{ SuspendedOK []string }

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
	case errors.Is(err, tenancy.ErrForbidden):
		return apperr.New(apperr.CodeForbidden, "")
	}
	return apperr.New(apperr.CodeServiceUnavailable, "")
}

// TenancyMW (7) resolves the workspace and member of every non-public, non-signed route and fills Actor.WorkspaceID and MemberType. It
// re-checks what the resolver returned (identity of workspace and member, token workspace) and refuses a workspace that is not active unless
// the operation is listed. Instance routes need the instance realm and carry no workspace (the header is ignored); the instance realm is
// refused everywhere else. A request that reaches it without a principal is a 401 (AuthMW missing). A nil resolver is a boot error.
func TenancyMW(d Deps, t tenancy.Middleware, o TenancyOptions) (Middleware, error) {
	if t == nil {
		return nil, errors.New("router: TenancyMW needs a tenancy.Middleware")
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
				return next(reqctx.WithActor(ctx, r.Actor), r)
			}
			res, err := t.Resolve(ctx, p, r.Header.Get("X-Draqen-Workspace"))
			w, m := res.Workspace, res.Member
			switch {
			case err != nil:
				return deny(tenancyErr(err))
			case w.ID == uuid.Nil || m.UserID != p.UserID || m.WorkspaceID != w.ID || m.MemberType == "":
				return deny(apperr.New(apperr.CodeForbidden, ""))
			case p.Credential.Kind != "session" && w.ID != p.ActiveWorkspaceID:
				return deny(reason(apperr.CodeForbidden, "workspace_mismatch"))
			case w.Status != "active" && !ok[r.Route.OperationID]:
				why := "workspace_inactive"
				if w.Status == "suspended" {
					why = "workspace_suspended"
				}
				return deny(reason(apperr.CodeForbidden, why))
			}
			r.Actor.WorkspaceID, r.Actor.MemberType = w.ID, m.MemberType
			return next(reqctx.WithActor(ctx, r.Actor), r)
		}
	}, nil
}
