package router_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// R-B03: every cell of 12-api-conventions 7.1 for the credential kinds, plus the secret-mint refusal for explorer tokens.
func TestCredentialEndpointMatrix(t *testing.T) {
	f := newFix()
	put := func(name, kind, aud string) {
		r := router.AuthResult{Status: "ok", Audience: aud, P: &identity.Principal{UserID: u1, ActiveWorkspaceID: wsA, Realm: "workspace", Credential: reqctx.Credential{Kind: kind, ID: uuid.NewString()}}}
		switch kind {
		case "session":
			r.SessionID = uuid.New()
		case "oauth":
			r.ActorID, r.ActorMode, r.OnBehalfOf = uuid.New(), "user", u1
		case "api_key":
			r.ActorID = uuid.New()
		}
		f.authn.Set(name, r)
	}
	put("m-session", "session", "")
	put("m-explorer", "explorer", "")
	put("m-key-api", "api_key", "api")
	put("m-key-mcp", "api_key", "mcp")
	put("m-oauth-api", "oauth", "api")
	put("m-oauth-mcp", "oauth", "mcp")
	put("m-key-none", "api_key", "")
	paths := []struct{ m, p string }{{"GET", "/v1/things"}, {"GET", "/mcp"}, {"POST", "/v1/oauth/revoke"}, {"GET", "/explorer/app"}, {"POST", "/v1/secrets"}, {"POST", "/v1/explorer-tokens"}, {"POST", "/v1/webhooks/in/x"}}
	want := map[string][]int{
		"m-session":   {200, 403, 200, 200, 200, 200, 401},
		"m-explorer":  {200, 403, 403, 200, 403, 403, 401},
		"m-key-api":   {200, 403, 200, 403, 200, 200, 401},
		"m-key-mcp":   {403, 200, 403, 403, 403, 403, 401},
		"m-oauth-api": {200, 403, 200, 403, 200, 200, 401},
		"m-oauth-mcp": {403, 200, 200, 403, 403, 403, 401},
		"m-key-none":  {401, 401, 401, 401, 401, 401, 401},
	}
	f.opts.MintsSecret = []string{"mintSecret"}
	h := f.handler(t)
	for tok, codes := range want {
		for i, c := range paths {
			if w := call(h, c.m, c.p, tok, ""); w.Code != codes[i] {
				t.Errorf("%s %s %s: got %d want %d %s", tok, c.m, c.p, w.Code, codes[i], w.Body)
			}
		}
	}
	if w := call(h, "GET", "/mcp", "m-session", ""); !contains(w.Body.String(), `"key_audience_mismatch"`) {
		t.Errorf("code missing: %s", w.Body)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// R-B04: only a suspended workspace is reachable through the allowlist.
func TestOnlySuspendedUsesAllowlist(t *testing.T) {
	for _, st := range []string{"deleted", "pending_deletion", "weird", ""} {
		f := newFix()
		f.ws.Add(identity.Workspace{ID: wsB, Slug: "beta", Status: st})
		f.tOpts.SuspendedOK = []string{"billing"}
		if w := call(f.handler(t), "GET", "/v1/billing", "key-b", ""); w.Code != 403 {
			t.Errorf("status %q: %d", st, w.Code)
		}
	}
	f := newFix()
	f.tOpts.SuspendedOK = []string{"billing"}
	if w := call(f.handler(t), "GET", "/v1/billing", "key-b", ""); w.Code != 200 {
		t.Errorf("suspended on allowlist: %d", w.Code)
	}
}
