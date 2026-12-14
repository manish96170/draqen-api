//go:build dbtest

package draft_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func TestPatchCreatesThenEditsWithVersions(t *testing.T) {
	r := newRig(t)
	add := op("status.add", m{"id": id(21), "name_i18n": m{"en": "N"}, "category": "started"})
	res, err := r.patch(wsA, wfA, 0, add)
	if err != nil || res.Draft.Version != 2 || len(res.Doc.Statuses) != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if _, err = r.patch(wsA, wfA, 1, add); !isConflict(err) {
		t.Fatalf("a stale expected_draft_version is 409: %v", err)
	}
	res, err = r.patch(wsA, wfA, 2, op("status.update", m{"id": id(21), "color": "#010203"}))
	if err != nil || res.Draft.Version != 3 || res.Doc.Statuses[2].Color != "#010203" {
		t.Fatalf("%v", err)
	}
}

func isConflict(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeConflict
}

func TestFailedBatchSavesNothing(t *testing.T) {
	r := newRig(t)
	_, err := r.patch(wsA, wfA, 0, op("status.add", m{"name_i18n": m{"en": "N"}, "category": "started"}), op("status.bogus", m{}))
	if err == nil {
		t.Fatal("must fail")
	}
	res, err := r.patch(wsA, wfA, 0, op("status.add", m{"name_i18n": m{"en": "M"}, "category": "started"}))
	if err != nil || res.Draft.Version != 2 || len(res.Doc.Statuses) != 3 {
		t.Fatalf("the failed batch left a trace: %v %+v", err, res.Doc)
	}
}

func TestPublishedStatusNeedsCompletedPlan(t *testing.T) {
	r := newRig(t)
	if _, err := r.patch(wsA, wfA, 0, op("status.remove", m{"id": id(12)})); err == nil {
		t.Fatal("published status without a plan")
	}
	if _, err := r.patch(wsA, wfA, 0, op("status.remove", m{"id": id(12), "plan_id": id(15)})); err == nil {
		t.Fatal("a plan that is not completed must fail")
	}
	res, err := r.patch(wsA, wfA, 0, op("status.remove", m{"id": id(12), "plan_id": id(14)}))
	if err != nil || len(res.Doc.Deletions) != 1 || len(res.Doc.Statuses) != 1 {
		t.Fatalf("a completed plan of that status removes it: %v", err)
	}
}

func TestLiveReadsAreTenantScoped(t *testing.T) {
	r := newRig(t)
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		l := draft.PgLive{}
		pub, err := l.PublishedStatuses(ctx, tx, wsA, wfA)
		if err != nil || len(pub) != 2 || !pub[id(11)] || !pub[id(12)] {
			t.Fatalf("own: %v %v", pub, err)
		}
		pub, err = l.PublishedStatuses(ctx, tx, wsB, wfB)
		if err != nil || len(pub) != 0 {
			t.Fatalf("RLS must hide the other workspace even with its id: %v %v", pub, err)
		}
		plans, err := l.CompletedPlans(ctx, tx, wsA, wfA)
		if err != nil || len(plans) != 1 || plans[id(14)] != id(12) {
			t.Fatalf("plans: %v %v", plans, err)
		}
		other, err := l.CompletedPlans(ctx, tx, wsB, wfB)
		if err != nil || len(other) != 0 {
			t.Fatalf("plans leak: %v", other)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDraftsAreTenantIsolated(t *testing.T) {
	r := newRig(t)
	if _, err := r.patch(wsA, wfA, 0, op("status.add", m{"id": id(21), "name_i18n": m{"en": "N"}, "category": "started"})); err != nil {
		t.Fatal(err)
	}
	res, err := r.patch(wsB, wfB, 0, op("status.add", m{"id": id(21), "name_i18n": m{"en": "N"}, "category": "started"}))
	if err != nil || res.Draft.Version != 2 || res.Draft.ID == uuid.Nil {
		t.Fatalf("workspace B has its own draft: %v", err)
	}
	var n int
	err = r.tx(wsB, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM config_drafts`).Scan(&n)
	})
	if err != nil || n != 1 {
		t.Fatalf("B sees %d drafts: %v", n, err)
	}
}
