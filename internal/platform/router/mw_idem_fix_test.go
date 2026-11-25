package router_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var idemRoutes = []router.Route{
	{Method: "POST", Pattern: "/v1/things", OperationID: "createThing", Auth: "bearer", Idempotent: true},
	{Method: "PATCH", Pattern: "/v1/things/{id}", OperationID: "patchThing", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/secrets", OperationID: "mintSecret", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/issues", OperationID: "createIssue", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/unlisted", OperationID: "unlisted", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/plain", OperationID: "plain", Auth: "bearer"},
	{Method: "GET", Pattern: "/v1/things", OperationID: "listThings", Auth: "bearer"},
}

// recStore records every byte handed to the store, to prove what is (not) written.
type recStore struct {
	*testkit.Idempotency
	log bytes.Buffer
}

func (s *recStore) Complete(ctx context.Context, c idempotency.Claim, st idempotency.Stored) error {
	s.log.WriteString("complete:" + string(st.Body) + "\n")
	return s.Idempotency.Complete(ctx, c, st)
}

func (s *recStore) Withhold(ctx context.Context, c idempotency.Claim, status int) error {
	s.log.WriteString("withhold\n")
	return s.Idempotency.Withhold(ctx, c, status)
}

type idemFix struct {
	*fix
	store *recStore
	opts  router.IdempotencyOptions
	runs  map[string]*atomic.Int32
	h     http.Handler
	wsD   uuid.UUID
}

func newIdemFix(t *testing.T, handlers map[string]router.Handler) *idemFix {
	f := &idemFix{fix: newFix(), store: &recStore{Idempotency: &testkit.Idempotency{Clock: testkit.NewClock(f0)}}, runs: map[string]*atomic.Int32{}, wsD: uuid.New()}
	f.ws.Add(identity.Workspace{ID: f.wsD, Slug: "delta", Status: "active"})
	f.mem.Add(identity.Membership{UserID: u1, WorkspaceID: f.wsD, Status: "active", MemberType: "internal"})
	p := *f.authnPrincipal("key-a")
	p.Credential.ID = uuid.NewString()
	f.authn.Set("key-a2", router.AuthResult{Status: "ok", P: &p, ActorID: uuid.New(), Audience: "api"})
	f.opts = router.IdempotencyOptions{RevealOnce: func(op string) bool { return op == "mintSecret" }, Routes: map[string]router.IdemRoute{
		"createThing": {Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return nil }},
		"patchThing":  {Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return nil }},
		"createIssue": {Mode: router.IdemWithhold}, "unlisted": {Mode: router.IdemWithhold},
	}}
	f.h = f.build(t, handlers)
	return f
}

func (f *idemFix) authnPrincipal(token string) *identity.Principal {
	r, _ := f.authn.Authenticate(context.Background(), router.AuthRequest{Authorization: token, Mode: "bearer"})
	return r.P
}

func (f *idemFix) build(t *testing.T, handlers map[string]router.Handler) http.Handler {
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: f.clk}
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	am, _ := router.AuthMW(d, f.authn, f.fix.opts)
	tm, _ := router.TenancyMW(d, svc, f.tOpts)
	f.opts.ClaimOnly = func(string) bool { return false }
	d.Middleware = []router.Middleware{am, tm, rateMW(t, d)}
	d.Idempotency = &router.IdempotencyConfig{Store: f.store, Options: f.opts}
	s, err := router.NewRegistry(idemRoutes, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range idemRoutes {
		n := &atomic.Int32{}
		f.runs[rt.OperationID] = n
		h := handlers[rt.OperationID]
		if h == nil {
			h = func(context.Context, *router.Request) (*router.Response, error) {
				return router.Created(map[string]string{"ok": "1"}), nil
			}
		}
		s.Handle(rt.OperationID, func(ctx context.Context, r *router.Request) (*router.Response, error) { n.Add(1); return h(ctx, r) })
	}
	m := &amux{}
	s.Mount(m)
	return m.h
}

func (f *idemFix) do(method, path, token, key, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", token)
	r.Header.Set("X-Draqen-Workspace", "alpha")
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f *idemFix) count(op string) int { return int(f.runs[op].Load()) }

var f0 = time.Unix(1_800_000_000, 0)

func problemCode(w *httptest.ResponseRecorder) string {
	b := w.Body.String()
	i := strings.Index(b, `"code":"`)
	if i < 0 {
		return ""
	}
	b = b[i+8:]
	return b[:strings.Index(b, `"`)]
}

func newRec() *httptest.ResponseRecorder { return httptest.NewRecorder() }
