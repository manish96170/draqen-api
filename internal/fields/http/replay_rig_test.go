package fieldshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"

	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
)

// replayGate records the atoms asked and denies the users in deny.
type replayGate struct {
	authz.Authorizer
	mu    sync.Mutex
	deny  map[string]bool
	asked []string
}

func (g *replayGate) Require(_ context.Context, a reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, atom)
	if g.deny[a.UserID.String()] {
		return apperr.New(apperr.CodeForbidden, "")
	}
	return nil
}

func (g *replayGate) take() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.asked
	g.asked = nil
	return out
}

type replayRig struct {
	s     *testkit.Server
	g     *replayGate
	runs  map[string]int
	ver   int
	alice testkit.TestActor
	bob   testkit.TestActor
}

var writeOps = map[string]bool{"createField": true, "updateField": true, "putFieldOptions": true, "archiveField": true, "restoreField": true,
	"putFieldConfigCells": true, "publishFieldConfigDraft": true, "restoreFieldConfigVersion": true}

func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	r := &replayRig{g: &replayGate{deny: map[string]bool{}}, runs: map[string]int{}, ver: 1}
	app := &bootstrap.App{Authz: r.g}
	decl := fieldshttp.DefsModule{}.IdempotencyRoutes(app)
	for k, v := range (fieldshttp.MatrixModule{}).IdempotencyRoutes(app) {
		decl[k] = v
	}
	var routes []router.Route
	h := map[string]router.Handler{}
	for _, rt := range gen.Routes {
		if !writeOps[rt.OperationID] {
			continue
		}
		rt.Entitlement = ""
		routes = append(routes, rt)
		op := rt.OperationID
		h[op] = func(_ context.Context, q *router.Request) (*router.Response, error) {
			r.runs[op]++
			if op == "putFieldOptions" {
				var b struct {
					ExpectedVersion int               `json:"expected_version"`
					Options         []json.RawMessage `json:"options"`
				}
				if err := q.Bind(&b); err != nil {
					return nil, err
				}
				if b.ExpectedVersion != r.ver {
					return nil, apperr.Conflict(nil)
				}
				r.ver++
				return router.JSON(http.StatusOK, map[string]any{"version": r.ver}), nil
			}
			return router.JSON(http.StatusOK, map[string]any{"n": r.runs[op]}), nil
		}
	}
	if len(decl) != len(writeOps) || len(routes) != len(writeOps) {
		t.Fatalf("declared %d, routes %d, want %d", len(decl), len(routes), len(writeOps))
	}
	for id, d := range decl {
		if !writeOps[id] || d.Mode != router.IdemStoreBody || d.Authorize == nil {
			t.Fatalf("%s: %+v", id, d)
		}
	}
	idem := &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{Routes: decl,
		RevealOnce: func(string) bool { return false }, ClaimOnly: func(string) bool { return false }}}
	r.s = testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: h, Idempotency: idem})
	ws := r.s.Workspace("alpha", "active")
	r.alice, r.bob = r.s.Member(t, ws, "internal"), r.s.Member(t, ws, "internal")
	return r
}

func (r *replayRig) put(t *testing.T, a testkit.TestActor, key, body string) testkit.Result {
	t.Helper()
	return r.do(t, a, http.MethodPut, "/v1/fields/018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91/options", key, body)
}

func (r *replayRig) do(t *testing.T, a testkit.TestActor, method, path, key, body string) testkit.Result {
	t.Helper()
	return r.s.DoHeader(t, a, method, path, body, http.Header{"Idempotency-Key": {key}})
}

const optBody = `{"expected_version":1,"options":[]}`
