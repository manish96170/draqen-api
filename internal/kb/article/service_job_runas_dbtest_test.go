//go:build dbtest

package article_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// perUser denies kb.publish to the listed users only: the permission of the job must be asked for the member who scheduled.
type perUser struct {
	*testkit.Authorizer
	deny map[uuid.UUID]bool
}

func (p perUser) Require(ctx context.Context, a reqctx.Actor, atom string, sc authz.Scope, hide bool) error {
	if atom == article.AtomPublish && p.deny[a.UserID] {
		return &apperr.Error{Code: apperr.CodeForbidden}
	}
	return p.Authorizer.Require(ctx, a, atom, sc, hide)
}

func TestDueJobRunsAsTheSchedulerNotAsTheSystem(t *testing.T) {
	ws := uid("job-runas")
	r := newRig(t, ws)
	f := r.at(t0)
	other := r.second(t, ws)
	a := r.scheduled(t, ws, "Mine", t0.Add(2*time.Minute)) // scheduled by internal(ws)
	svc := r.withStore(t, perUser{r.auth, map[uuid.UUID]bool{other.UserID: true}}, article.AllowAll{}, article.PgStore{})
	f.Set(t0.Add(3 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, svc), r, ws); err != nil || r.status(t, ws, a.ID) != "published" {
		t.Fatalf("another member lacking kb.publish must not matter: %v", err)
	}
	b := r.scheduled(t, ws, "Denied", t0.Add(6*time.Minute))
	svc = r.withStore(t, perUser{r.auth, map[uuid.UUID]bool{internal(ws).UserID: true}}, article.AllowAll{}, article.PgStore{})
	f.Set(t0.Add(7 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, svc), r, ws); err != nil || r.status(t, ws, b.ID) != "draft" || len(r.failed(t, ws, b.ID)) != 1 {
		t.Fatalf("the scheduler lost kb.publish: %v %s", err, r.status(t, ws, b.ID))
	}
}

func TestDueJobNullSchedulerFailsClosed(t *testing.T) {
	ws := uid("job-nullby")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Legacy", t0.Add(2*time.Minute))
	r.owner(t, ws, `UPDATE kb_articles SET scheduled_by_id = NULL WHERE id = '`+a.ID.String()+`'`)
	f.Set(t0.Add(3 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, r.svc), r, ws); err != nil {
		t.Fatal(err)
	}
	if got := r.failed(t, ws, a.ID); len(got) != 1 || got[0] != article.ReasonPermissionLost || r.status(t, ws, a.ID) != "draft" {
		t.Fatalf("%v %s", got, r.status(t, ws, a.ID))
	}
}

func TestDueJobLapsedPlanFailsAsEntitlementMissing(t *testing.T) {
	ws := uid("job-plan")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Lapsed", t0.Add(2*time.Minute))
	svc := r.withStore(t, r.auth, article.AllowAll{Deny: []string{article.FeatureKB}}, article.PgStore{})
	f.Set(t0.Add(3 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, svc), r, ws); err != nil {
		t.Fatal(err)
	}
	if got := r.failed(t, ws, a.ID); len(got) != 1 || got[0] != "entitlement_missing" {
		t.Fatalf("%v", got)
	}
}

func TestDueJobFiresWithinNinetySecondsOfDue(t *testing.T) {
	ws := uid("job-lag")
	r := newRig(t, ws)
	f := r.at(t0)
	due := t0.Add(2 * time.Minute)
	a := r.scheduled(t, ws, "Lag", due)
	j := r.dueJobs(t, ws, r.svc)
	f.Set(due.Add(-time.Second))
	if err := runJob(j, r, ws); err != nil || r.status(t, ws, a.ID) != "draft+scheduled" {
		t.Fatalf("early: %v", err)
	}
	f.Set(due.Add(89 * time.Second)) // worst case of a 60 s tick plus pickup, still inside the promise
	if err := runJob(j, r, ws); err != nil || r.status(t, ws, a.ID) != "published" {
		t.Fatalf("89 s after due: %v %s", err, r.status(t, ws, a.ID))
	}
}
