package rebind_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type denyAll struct{ authz.Authorizer }

func (denyAll) Require(context.Context, reqctx.Actor, string, authz.Scope, bool) error {
	return apperr.New(apperr.CodeForbidden, "")
}

func TestPlannerAuthorizesBeforeReading(t *testing.T) {
	read := false
	f := fakeStatuses{byWF: map[uuid.UUID][]*engine.Status{}}
	p, err := rebind.NewPlanner(denyAll{}, &spyStatuses{fakeStatuses: f, read: &read})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Propose(context.Background(), &testkit.Tx{}, reqctx.Actor{WorkspaceID: ws}, oldWF, newWF)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeForbidden || read {
		t.Fatalf("err = %v, statuses read = %v", err, read)
	}
}

type spyStatuses struct {
	fakeStatuses
	read *bool
}

func (s *spyStatuses) Statuses(ctx context.Context, q db.Querier, w, wf uuid.UUID) ([]*engine.Status, error) {
	*s.read = true
	return s.fakeStatuses.Statuses(ctx, q, w, wf)
}

func TestPlannerFailsClosedWithoutWorkspaceOrWorkflow(t *testing.T) {
	f := fakeStatuses{byWF: map[uuid.UUID][]*engine.Status{oldWF: {st(oldA, "unstarted", "a", true)}}}
	p, _ := rebind.NewPlanner(&testkit.Authorizer{}, f)
	if _, err := p.Propose(context.Background(), &testkit.Tx{}, reqctx.Actor{}, oldWF, newWF); !errors.Is(err, rebind.ErrNoWorkspace) {
		t.Fatalf("no workspace: %v", err)
	}
	if _, err := p.Propose(context.Background(), &testkit.Tx{}, reqctx.Actor{WorkspaceID: ws}, oldWF, newWF); !errors.Is(err, rebind.ErrWorkflowNotFound) {
		t.Fatalf("empty target workflow: %v", err)
	}
}
