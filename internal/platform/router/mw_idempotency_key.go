package router

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// key builds the claim key from what AuthMW and TenancyMW proved: without both proofs, a workspace, or a credential of a closed kind the
// request is refused (fail closed), so the key can never be shared between credentials or workspaces.
func (m *idem) key(ctx context.Context, r *Request, value string) (idempotency.Key, error) {
	p, has := principalFrom(ctx)
	if !has || ctx.Value(tenantKey{}) != true {
		return idempotency.Key{}, apperr.New(apperr.CodeUnauthenticated, "")
	}
	if r.Actor.WorkspaceID == uuid.Nil {
		return idempotency.Key{}, apperr.New(apperr.CodeForbidden, "")
	}
	id := p.Credential.ID
	if p.Credential.Kind == "session" {
		id = ""
		if r.Actor.SessionID != uuid.Nil {
			id = r.Actor.SessionID.String()
		}
	}
	kinds := map[string]string{"api_key": "apikey", "oauth": "oauth", "session": "session"}
	kind, ok := kinds[p.Credential.Kind]
	if !ok || id == "" {
		return idempotency.Key{}, apperr.New(apperr.CodeForbidden, "")
	}
	return idempotency.Key{Workspace: r.Actor.WorkspaceID, Credential: idempotency.CredentialRef{Kind: kind, ID: id},
		Scope: idempotency.Scope(r.Method, r.Route.Pattern), Value: value}, nil
}
