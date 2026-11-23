package router

import (
	"context"
	"net/netip"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
)

// AuthRequest is what the Authenticator sees (F01 8.2 shape, reduced). Authenticator, AuthRequest, AuthResult and AuthOptions are not in F00
// 2.2 as Go (it names identity.Authenticator with no signature): unapproved, owner question.
type AuthRequest struct {
	Authorization, WorkspaceHint, Client, UserAgent string
	IP                                              netip.Addr
	OperationID                                     string
	Mode                                            AuthMode
}

// AuthResult: Status is "ok", "unauthenticated" or "forbidden"; anything else, or ok without a principal, is a 401. Reason is read only on
// "forbidden" and only from the allowlist of forbiddenReasons. ViewAsID is the view-as session of the credential (uuid.Nil when none);
// IsInstanceAdmin comes from the principal realm only. The identity fields are trusted, typed output of the authenticator (12 7.1, F19
// RULE-34): Audience ("api" or "mcp") for api_key, oauth and app_user; SessionID for session; ActorID for every non-user credential
// (key, app user or share link id); ActorMode ("user" or "app") for oauth, with OnBehalfOf the grantor when it is "user".
type AuthResult struct {
	Status, Reason, Audience, ActorMode string
	P                                   *identity.Principal
	ViewAsID, SessionID, ActorID        uuid.UUID
	OnBehalfOf                          uuid.UUID
}

type Authenticator interface {
	Authenticate(ctx context.Context, r AuthRequest) (AuthResult, error)
}

// AuthOptions: Signed verifies a "signed" edge route (HMAC or bearer secret); without it every signed route is refused. ViewAsBlocked is the
// hook of 01 that counts a blocked view-as write and reports a failure; ViewAsEnabled makes a nil hook a boot error. MintsSecret lists the
// operation ids with x-mints-secret (an explorer token is refused there).
type AuthOptions struct {
	Signed        func(ctx context.Context, r *Request) error
	ViewAsBlocked func(ctx context.Context, viewAs uuid.UUID) error
	ViewAsEnabled bool
	MintsSecret   []string
}
