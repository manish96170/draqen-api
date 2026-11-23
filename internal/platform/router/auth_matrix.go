package router

import (
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var actorTypes = map[string]reqctx.ActorType{"session": "user", "explorer": "user", "api_key": "api_key", "oauth": "app", "app_user": "app", "share_link": "share_link"}

// forbiddenReasons is the closed list of authenticator reasons rendered as a code; any other text is dropped (never echoed).
var forbiddenReasons = map[string]apperr.Code{"account_banned": apperr.CodeAccountBanned, "key_audience_mismatch": apperr.CodeKeyAudienceMismatch}

func endpointClass(pattern string) string {
	switch {
	case pattern == "/mcp" || strings.HasPrefix(pattern, "/mcp/"):
		return "mcp"
	case strings.HasPrefix(pattern, "/v1/oauth/"):
		return "oauth"
	case strings.HasPrefix(pattern, "/v1/webhooks/in/"):
		return "webhook"
	case pattern == "/explorer" || strings.HasPrefix(pattern, "/explorer/"):
		return "explorer"
	}
	return "api"
}

// credentialErr applies the credential-by-endpoint matrix of 12-api-conventions 7.1 (R2-S5); every cell not marked yes is refused.
func credentialErr(res AuthResult, kind, op, class string, mints map[string]bool) error {
	mismatch := apperr.New(apperr.CodeKeyAudienceMismatch, "")
	aud, keyed := res.Audience, kind == "api_key" || kind == "oauth" || kind == "app_user"
	switch {
	case class == "webhook":
		return apperr.New(apperr.CodeUnauthenticated, "")
	case keyed && aud != "api" && aud != "mcp":
		return apperr.New(apperr.CodeUnauthenticated, "")
	}
	allowed := false
	switch kind {
	case "session":
		allowed = class != "mcp"
	case "explorer":
		if class == "api" && (mints[op] || op == "createExplorerToken") {
			return apperr.New(apperr.CodeForbidden, "")
		}
		allowed = class == "api" || class == "explorer"
	case "api_key":
		allowed = (aud == "mcp") == (class == "mcp") && class != "explorer"
	case "oauth":
		allowed = class == "oauth" || (aud == "mcp") == (class == "mcp") && class != "explorer"
	case "app_user":
		allowed = class == "api" && aud == "api" || class == "mcp" && aud == "mcp"
	case "share_link":
		allowed = class == "api"
	}
	if !allowed {
		return mismatch
	}
	return nil
}

// actorFrom builds the actor from the typed result and rejects a result without the identity its credential kind needs (a 401).
func actorFrom(res AuthResult) (reqctx.Actor, bool) {
	p := res.P
	a := reqctx.Actor{UserID: p.UserID, ActorType: actorTypes[p.Credential.Kind], ActorID: p.UserID, Credential: p.Credential, ViewAsID: res.ViewAsID,
		IsInstanceAdmin: p.Realm == "instance"}
	switch kind := p.Credential.Kind; {
	case kind == "session" && res.SessionID == uuid.Nil:
		return a, false
	case kind == "session":
		a.SessionID = res.SessionID
	case kind != "explorer":
		if a.ActorID = res.ActorID; a.ActorID == uuid.Nil {
			return a, false
		}
	}
	if p.Credential.Kind == "oauth" {
		switch {
		case res.ActorMode == "user" && res.OnBehalfOf == p.UserID:
			a.OnBehalfOf = res.OnBehalfOf
		case res.ActorMode != "app" || res.OnBehalfOf != uuid.Nil:
			return a, false
		}
	}
	return a, true
}
