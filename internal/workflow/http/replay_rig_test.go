package workflowhttp_test

import (
	"context"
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
	workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"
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
	l     *life
	alice testkit.TestActor
	bob   testkit.TestActor
}

var replayOps = map[string]bool{"archiveWorkflow": true, "restoreWorkflow": true, "patchWorkflowDraft": true, "publishWorkflowDraft": true, "restoreWorkflowVersion": true}

// newReplayRig serves the real handlers over the in-memory ports behind the replay middleware with the routes the module declares.
func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	r := &replayRig{g: &replayGate{deny: map[string]bool{}}, l: newLife()}
	decl := workflowhttp.LifecycleModule{}.IdempotencyRoutes(&bootstrap.App{Authz: r.g})
	d := lifeDeps(r.l, r.g)
	h := map[string]router.Handler{"archiveWorkflow": workflowhttp.ArchiveWorkflow(d), "restoreWorkflow": workflowhttp.RestoreWorkflow(d),
		"patchWorkflowDraft": workflowhttp.PatchWorkflowDraft(d), "publishWorkflowDraft": workflowhttp.PublishWorkflowDraft(d),
		"restoreWorkflowVersion": workflowhttp.RestoreWorkflowVersion(d)}
	var routes []router.Route
	for _, rt := range gen.Routes {
		if replayOps[rt.OperationID] {
			rt.Entitlement = ""
			routes = append(routes, rt)
		}
	}
	if len(decl) != len(replayOps) || len(routes) != len(replayOps) {
		t.Fatalf("declared %d, routes %d, want %d", len(decl), len(routes), len(replayOps))
	}
	for id, dr := range decl {
		if !replayOps[id] || dr.Mode != router.IdemStoreBody || dr.Authorize == nil {
			t.Fatalf("%s: %+v", id, dr)
		}
	}
	idem := &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{Routes: decl,
		RevealOnce: func(string) bool { return false }, ClaimOnly: func(string) bool { return false }}}
	r.s = testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: h, Idempotency: idem})
	ws := r.s.Workspace("alpha", "active")
	r.alice, r.bob = r.s.Member(t, ws, "internal"), r.s.Member(t, ws, "internal")
	return r
}

func (r *replayRig) do(t *testing.T, a testkit.TestActor, method, path, key string, body any) testkit.Result {
	t.Helper()
	return r.s.DoHeader(t, a, method, path, body, http.Header{"Idempotency-Key": {key}})
}

func (r *replayRig) runs(call string) int {
	n := 0
	for _, c := range r.l.calls {
		if c == call {
			n++
		}
	}
	return n
}
