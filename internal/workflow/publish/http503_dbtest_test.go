//go:build dbtest

package publish_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

type countSLA struct {
	publish.UnavailableSLA
	n int
}

func (c *countSLA) ApplyPause(ctx context.Context, tx db.Tx, ch publish.PauseChange, src string) error {
	c.n++
	return c.UnavailableSLA.ApplyPause(ctx, tx, ch, src)
}

type countRecompute struct {
	publish.UnavailableRecompute
	n int
}

func (c *countRecompute) EnqueueRecompute(ctx context.Context, tx db.Tx, wf uuid.UUID, ids []uuid.UUID) error {
	c.n++
	return c.UnavailableRecompute.EnqueueRecompute(ctx, tx, wf, ids)
}

// httpRig serves the real PublishWorkflowDraft handler and the module's replay route over the production unavailable adapters and the real database.
func httpRig(t *testing.T) (*rig, *countSLA, *countRecompute, *testkit.Server, testkit.TestActor) {
	t.Helper()
	r := newDBRig(t, true, "workflow.edit", "workflow.transitions.edit", "gate.manage", "sla.policy.manage", "workflow.publish")
	sla, rc := &countSLA{}, &countRecompute{}
	dom, err := publish.NewDomain(publish.DomainDeps{Store: publish.PgStore{}, SLA: sla, Recompute: rc, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{true}})
	if err != nil {
		t.Fatal(err)
	}
	eng, err := config.New(config.Deps{Domains: []config.Domain{dom}, Entitlements: entFake{true}})
	if err != nil {
		t.Fatal(err)
	}
	if r.svc, err = publish.New(r.az, eng, publish.PgStore{}, dom, draft.PgLive{}, nil); err != nil {
		t.Fatal(err)
	}
	inner := workflowhttp.PublishWorkflowDraft(workflowhttp.Deps{DB: r.h, Gate: r.az, Publisher: r.svc})
	h := func(_ context.Context, q *router.Request) (*router.Response, error) {
		q.Actor = reqctx.Actor{WorkspaceID: wsA, UserID: admin, MemberType: "internal", ActorType: "user"}
		q.Params = map[string]string{"id": wfA.String()}
		return inner(r.ctx(wsA), q)
	}
	var routes []router.Route
	for _, rt := range gen.Routes {
		if rt.OperationID == "publishWorkflowDraft" {
			rt.Entitlement = ""
			routes = append(routes, rt)
		}
	}
	decl := workflowhttp.LifecycleModule{}.IdempotencyRoutes(&bootstrap.App{Authz: r.az})
	idem := &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{Routes: map[string]router.IdemRoute{"publishWorkflowDraft": decl["publishWorkflowDraft"]},
		RevealOnce: func(string) bool { return false }, ClaimOnly: func(string) bool { return false }}}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{"publishWorkflowDraft": h}, Idempotency: idem})
	return r, sla, rc, s, s.Member(t, s.Workspace("alpha", "active"), "internal")
}

func (r *rig) unchanged(t *testing.T, d config.Draft, epoch string) {
	t.Helper()
	if got := r.count(t, wsA, `SELECT color || category FROM statuses WHERE id = $1`, id(2)); got != "#8A8F98started" {
		t.Fatalf("status row changed: %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM config_versions WHERE subject_id = $1`, wfA); got != "0" {
		t.Fatalf("versions %s", got)
	}
	if got := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA); got != epoch {
		t.Fatalf("epoch %s -> %s", epoch, got)
	}
	if got := r.count(t, wsA, `SELECT published_version FROM workflows WHERE id = $1`, wfA); got != "1" {
		t.Fatalf("published_version %s", got)
	}
	if got := r.count(t, wsA, `SELECT status FROM config_drafts WHERE id = $1`, d.ID); got != "open" {
		t.Fatalf("draft %s", got)
	}
	for _, typ := range []string{"status.updated", "config_version.published", "workflow.updated"} {
		if n := len(r.outbox(t, wsA, typ)); n != 0 {
			t.Fatalf("%d %s events survived", n, typ)
		}
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM jobs WHERE kind = 'issues.recompute_status_category'`); got != "0" {
		t.Fatalf("jobs %s", got)
	}
}

// The mounted publish answers 503 service_unavailable, with the standard body, when an adapter is missing, writes nothing, and the 5xx is never stored for replay.
func TestMountedPublishFailsClosedWith503(t *testing.T) {
	cases := map[string][]draft.Op{
		"category change": {upd(2, `,"category":"unstarted"`)},
		"sla pause":       {op(draft.OpStatusSLAPause, `{"id":"`+id(2).String()+`","enabled":true}`)},
	}
	for name, ops := range cases {
		r, sla, rc, s, me := httpRig(t)
		d := r.patch(t, ops...)
		before := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA)
		body := `{"expected_draft_version":` + itoa(d.Version) + `}`
		var first testkit.Result
		for i := 0; i < 2; i++ {
			got := s.DoHeader(t, me, http.MethodPost, "/v1/workflows/"+wfA.String()+"/publish", body, http.Header{"Idempotency-Key": {"k1"}})
			if got.Status != http.StatusServiceUnavailable || !strings.Contains(string(got.Body), `"code":"service_unavailable"`) || got.Header.Get("Idempotent-Replay") != "" {
				t.Fatalf("%s try %d: %d %s %v", name, i, got.Status, got.Body, got.Header)
			}
			if strings.Contains(string(got.Body), "unavailable:") || strings.Contains(string(got.Body), "publish:") {
				t.Fatalf("%s: internal detail leaked: %s", name, got.Body)
			}
			if i == 0 {
				first = got
			}
		}
		_ = first
		if sla.n+rc.n != 2 {
			t.Fatalf("%s: the retry with the same key must run again (5xx is not stored): sla %d recompute %d", name, sla.n, rc.n)
		}
		r.unchanged(t, d, before)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
