//go:build dbtest

package publish_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Tenant isolation: a workflow, version or status of workspace B is invisible to workspace A on every entry point.
func TestTenantIsolation(t *testing.T) {
	r := newDBRig(t, true, all...)
	var nf *apperr.Error
	if _, err := r.publish(wsA, wfB, 1); !errors.As(err, &nf) || nf.Code != apperr.CodeNotFound {
		t.Fatalf("publish of a foreign workflow: %v", err)
	}
	if _, err := r.restore(wsA, wfB, 1); !errors.As(err, &nf) || nf.Code != apperr.CodeNotFound {
		t.Fatalf("restore of a foreign workflow: %v", err)
	}
	err := r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		_, err := r.svc.ListVersions(ctx, q, reqctx.Actor{WorkspaceID: wsA, UserID: admin}, wfB, 10, 0)
		return err
	})
	if !errors.As(err, &nf) || nf.Code != apperr.CodeNotFound {
		t.Fatalf("list versions of a foreign workflow: %v", err)
	}
	err = r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		_, err := r.dom.Snapshot(ctx, q, wsA, publishSubject(wfB))
		return err
	})
	if !errors.As(err, &nf) {
		t.Fatalf("snapshot of a foreign workflow: %v", err)
	}
	err = r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		st, err := publishPg().StatusStates(ctx, q, wsA, []uuid.UUID{id(21), id(1)})
		if _, leaked := st[id(21)]; leaked || len(st) != 1 {
			t.Errorf("foreign status leaked into the state read: %v", st)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVersionsListAndGet(t *testing.T) {
	r := newDBRig(t, true, all...)
	for _, c := range []string{"#111111", "#222222", "#333333"} {
		d := r.patch(t, upd(2, `,"color":"`+c+`"`))
		if _, err := r.publish(wsA, wfA, d.Version); err != nil {
			t.Fatal(err)
		}
	}
	actor := reqctx.Actor{WorkspaceID: wsA, UserID: admin}
	var page publishPage
	err := r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		var err error
		page, err = r.svc.ListVersions(ctx, q, actor, wfA, 2, 0)
		return err
	})
	if err != nil || len(page.Nodes) != 2 || !page.HasNext || page.Nodes[0].Number != 3 || page.Nodes[1].Number != 2 {
		t.Fatalf("page 1: %+v %v", page, err)
	}
	err = r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		var err error
		page, err = r.svc.ListVersions(ctx, q, actor, wfA, 2, 2)
		return err
	})
	if err != nil || len(page.Nodes) != 1 || page.HasNext || page.Nodes[0].Number != 1 || page.Nodes[0].DiffSummary["changed"] == 0 {
		t.Fatalf("page 2: %+v %v", page, err)
	}
	err = r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		v, err := r.svc.GetVersion(ctx, q, actor, wfA, 2)
		if err == nil && (v.Number != 2 || len(v.Snapshot) == 0 || v.Source != "publish") {
			t.Errorf("version %+v", v)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = r.h.Read(r.ctx(wsB), func(ctx context.Context, q db.Querier) error {
		_, err := r.svc.GetVersion(ctx, q, reqctx.Actor{WorkspaceID: wsB, UserID: admin}, wfA, 2)
		return err
	})
	var nf *apperr.Error
	if !errors.As(err, &nf) || nf.Code != apperr.CodeNotFound {
		t.Fatalf("another workspace reading versions of wfA: %v", err)
	}
}
