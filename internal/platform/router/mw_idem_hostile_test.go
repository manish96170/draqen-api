package router_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const marker = "SECRET-MARKER-7f3a"

func secretHandler(context.Context, *router.Request) (*router.Response, error) {
	return router.Created(map[string]string{"secret": marker}), nil
}

func TestIdemRevealOnceNeverWritten(t *testing.T) {
	f := newIdemFix(t, map[string]router.Handler{"mintSecret": secretHandler})
	if a := f.do("POST", "/v1/secrets", tok, "k", `{}`); a.Code != 201 || !strings.Contains(a.Body.String(), marker) {
		t.Fatal("the first call returns the secret once")
	}
	w := f.do("POST", "/v1/secrets", tok, "k", `{}`)
	if w.Code != 409 || problemCode(w) != "replay_unavailable" || strings.Contains(w.Body.String(), marker) || f.count("mintSecret") != 1 {
		t.Fatalf("replay: %d %s", w.Code, w.Body)
	}
	if strings.Contains(f.store.log.String(), marker) || !strings.Contains(f.store.log.String(), "withhold") {
		t.Fatalf("the store saw %q", f.store.log.String())
	}
}

func TestIdemRevealOncePredicateWinsOverRouteMode(t *testing.T) {
	f := newIdemFix(t, map[string]router.Handler{"mintSecret": secretHandler})
	f.opts.Routes["mintSecret"] = router.IdemRoute{Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return nil }}
	f.h = f.build(t, map[string]router.Handler{"mintSecret": secretHandler})
	f.do("POST", "/v1/secrets", tok, "k", `{}`)
	if strings.Contains(f.store.log.String(), marker) {
		t.Fatal("a reveal-once route listed as StoreBody must still be withheld")
	}
}

func TestIdemUnlistedRouteStoresNothing(t *testing.T) {
	f := newIdemFix(t, map[string]router.Handler{"unlisted": secretHandler})
	f.do("POST", "/v1/unlisted", tok, "k", `{}`)
	if w := f.do("POST", "/v1/unlisted", tok, "k", `{}`); problemCode(w) != "replay_unavailable" || strings.Contains(f.store.log.String(), marker) {
		t.Fatal("an operation the boot code did not list is claim-only")
	}
}

func TestIdemReferenceRereadsUnderCallerPredicate(t *testing.T) {
	id, deleted := uuid.New(), false
	h := map[string]router.Handler{"createIssue": func(ctx context.Context, r *router.Request) (*router.Response, error) {
		c, _ := router.IdempotencyFrom(ctx)
		c.Record(id, uuid.New(), 7)
		return router.Created(map[string]string{"title": "first"}), nil
	}}
	f := newIdemFix(t, h)
	f.opts.Routes["createIssue"] = router.IdemRoute{Mode: router.IdemReference, Reread: func(_ context.Context, _ *router.Request, st idempotency.Stored) (*router.Response, error) {
		if deleted || st.ResourceRef != id || st.Body != nil {
			return nil, apperr.NotFound("issue")
		}
		return router.JSON(200, map[string]string{"title": "current"}), nil
	}}
	f.h = f.build(t, h)
	f.do("POST", "/v1/issues", tok, "k", `{}`)
	w := f.do("POST", "/v1/issues", tok, "k", `{}`)
	if w.Code != 201 || !strings.Contains(w.Body.String(), "current") || w.Header().Get("Draqen-Sync-Id") != "7" || w.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("replay re-reads: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if strings.Contains(f.store.log.String(), "first") {
		t.Fatal("an issue-family body is never stored")
	}
	deleted = true
	if w := f.do("POST", "/v1/issues", tok, "k", `{}`); w.Code != 404 || f.count("createIssue") != 1 {
		t.Fatalf("a deleted resource answers 404, not the old body: %d %s", w.Code, w.Body)
	}
}

func TestIdemReplayRerunsAuthzAndAuthentication(t *testing.T) {
	f := newIdemFix(t, nil)
	f.do("POST", "/v1/things", tok, "k", `{}`)
	f.authn.Set(tok, router.AuthResult{Status: "unauthenticated"})
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 401 {
		t.Fatalf("revoked credential: %d", w.Code)
	}
	f.do("POST", "/v1/things", "key-a2", "k", `{}`)
	f.opts.Routes["createThing"] = router.IdemRoute{Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return apperr.New(apperr.CodeForbidden, "") }}
	f.h = f.build(t, nil)
	if w := f.do("POST", "/v1/things", "key-a2", "k", `{}`); w.Code != 403 || strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("Authorize denies a stored replay: %d %s", w.Code, w.Body)
	}
}

func TestIdemStoreErrorFailsClosed(t *testing.T) {
	f := newIdemFix(t, nil)
	f.store.Fail("begin", errors.New("db down"))
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 503 || f.count("createThing") != 0 {
		t.Fatalf("store error must refuse the write: %d runs %d", w.Code, f.count("createThing"))
	}
}

func TestIdemBadKeys(t *testing.T) {
	f := newIdemFix(t, nil)
	for name, k := range map[string]string{"long": strings.Repeat("k", 256), "control": "a\x01b", "empty": ""} {
		if w := f.do("POST", "/v1/things", tok, "", `{}`, "Idempotency-Key", k); w.Code != 400 {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	if w := f.do("POST", "/v1/things", tok, strings.Repeat("k", 255), `{}`); w.Code != 201 {
		t.Fatal("255 characters are allowed")
	}
}

func TestIdemBootErrorsAndOmission(t *testing.T) {
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rev := func(string) bool { return false }
	var typed *testkit.Idempotency
	for name, tc := range map[string]struct {
		s router.IdempotencyOptions
		v idempotency.Store
	}{
		"nil store":                {router.IdempotencyOptions{RevealOnce: rev}, nil},
		"typed nil":                {router.IdempotencyOptions{RevealOnce: rev}, typed},
		"no predicate":             {router.IdempotencyOptions{}, &testkit.Idempotency{}},
		"reference without reread": {router.IdempotencyOptions{RevealOnce: rev, Routes: map[string]router.IdemRoute{"x": {Mode: router.IdemReference}}}, &testkit.Idempotency{}},
		"store without authorize":  {router.IdempotencyOptions{RevealOnce: rev, Routes: map[string]router.IdemRoute{"x": {Mode: router.IdemStoreBody}}}, &testkit.Idempotency{}},
	} {
		if _, err := router.IdempotencyMW(d, tc.v, tc.s); err == nil {
			t.Fatalf("%s must be a boot error", name)
		}
	}
	// Auth and tenancy omitted: the middleware refuses to claim for an unproven caller.
	d.Problem = apperr.Policy{}
	d.Idempotency = &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{RevealOnce: rev, ClaimOnly: rev,
		Routes: map[string]router.IdemRoute{"createThing": {}, "patchThing": {}, "mintSecret": {}, "createIssue": {}, "unlisted": {}}}}
	s, err := router.NewRegistry(idemRoutes, d)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, rt := range idemRoutes {
		s.Handle(rt.OperationID, func(context.Context, *router.Request) (*router.Response, error) { n++; return router.Created(nil), nil })
	}
	m := &amux{}
	s.Mount(m)
	r, _ := http.NewRequest("POST", "/v1/things", strings.NewReader(`{}`))
	r.Header.Set("Authorization", "x")
	r.Header.Set("Idempotency-Key", "k")
	w := newRec()
	m.h.ServeHTTP(w, r)
	if w.Code != 401 || n != 0 {
		t.Fatalf("without auth and tenancy: %d, handler ran %d", w.Code, n)
	}
}
