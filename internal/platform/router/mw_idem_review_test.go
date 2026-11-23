package router_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

func TestIdemSessionsOfOneUserNeverShareAClaim(t *testing.T) {
	f := newIdemFix(t, nil)
	p := *f.authnPrincipal("session-a")
	p.Credential.ID = "shared-credential-metadata"
	for _, tk := range []string{"sess-1", "sess-2"} {
		f.authn.Set(tk, router.AuthResult{Status: "ok", P: &p, SessionID: uuid.New()})
	}
	f.do("POST", "/v1/things", "sess-1", "k", `{}`)
	w := f.do("POST", "/v1/things", "sess-2", "k", `{}`)
	if w.Header().Get("Idempotent-Replay") != "" || f.count("createThing") != 2 {
		t.Fatalf("two sessions replayed each other: runs %d", f.count("createThing"))
	}
	if f.do("POST", "/v1/things", "sess-2", "k", `{}`).Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("a session replays its own answer")
	}
}

func TestIdemReferenceModeReplaysA4xx(t *testing.T) {
	h := map[string]router.Handler{"createIssue": func(context.Context, *router.Request) (*router.Response, error) {
		return nil, apperr.Validation(apperr.FieldError{Code: "required", Message: "Title is required."})
	}}
	f := newIdemFix(t, h)
	f.opts.Routes["createIssue"] = router.IdemRoute{Mode: router.IdemReference, Reread: func(context.Context, *router.Request, idempotency.Stored) (*router.Response, error) {
		return nil, apperr.NotFound("issue")
	}}
	f.h = f.build(t, h)
	a := f.do("POST", "/v1/issues", tok, "k", `{}`)
	b := f.do("POST", "/v1/issues", tok, "k", `{}`)
	if a.Code != 400 || b.Code != 400 || b.Header().Get("Idempotent-Replay") != "true" || f.count("createIssue") != 1 || !strings.Contains(b.Body.String(), "Title is required") {
		t.Fatalf("4xx replay: %d %d %v %s runs %d", a.Code, b.Code, b.Header(), b.Body, f.count("createIssue"))
	}
}
