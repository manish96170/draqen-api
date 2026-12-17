package lifecycle_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

var actor = reqctx.Actor{WorkspaceID: wsID, UserID: wfID, ActorType: "user", MemberType: "internal"}

func run(t *testing.T, fn func(ctx context.Context, tx db.Tx) error) error {
	t.Helper()
	d := &testkit.DB{As: actor}
	return d.WithTx(context.Background(), db.TxOptions{Workspace: wsID}, fn)
}

func problem(t *testing.T, err error) *apperr.Error {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not a problem: %v", err)
	}
	return ae
}

func TestArchiveIsBlockedWhileBound(t *testing.T) {
	m := newMem()
	m.bindings = 2
	s := service(t, m, &testkit.Authorizer{})
	err := run(t, func(ctx context.Context, tx db.Tx) error { _, err := s.Archive(ctx, tx, actor, wfID); return err })
	p := problem(t, err)
	if p.Code != lifecycle.ProblemInUse || p.Status != http.StatusConflict || p.Extensions["code"] != lifecycle.CodeInUse || m.row.ArchivedAt != nil || len(m.events) != 0 {
		t.Fatalf("RULE-30: %+v archived=%v events=%v", p, m.row.ArchivedAt, m.events)
	}
}

func TestArchiveAndRestoreEmitOnceAndRepeat(t *testing.T) {
	m := newMem()
	s := service(t, m, &testkit.Authorizer{})
	step := func(f func(ctxt context.Context, tx db.Tx) (lifecycle.View, error)) lifecycle.View {
		var v lifecycle.View
		if err := run(t, func(ctx context.Context, tx db.Tx) (err error) { v, err = f(ctx, tx); return }); err != nil {
			t.Fatal(err)
		}
		return v
	}
	arch := func(ctx context.Context, tx db.Tx) (lifecycle.View, error) { return s.Archive(ctx, tx, actor, wfID) }
	rest := func(ctx context.Context, tx db.Tx) (lifecycle.View, error) { return s.Restore(ctx, tx, actor, wfID) }
	if v := step(arch); v.ArchivedAt == nil {
		t.Fatal("not archived")
	}
	step(arch)
	if v := step(rest); v.ArchivedAt != nil {
		t.Fatal("not restored")
	}
	step(rest)
	if len(m.events) != 2 || m.events[0] != "workflow.archived" || m.events[1] != "workflow.restored" {
		t.Fatalf("events %v (a repeat must not emit again)", m.events)
	}
}

func TestMissingWorkflowAndDeniedAtoms(t *testing.T) {
	m := newMem()
	m.found = false
	a := &testkit.Authorizer{}
	s := service(t, m, a)
	err := run(t, func(ctx context.Context, tx db.Tx) error { _, err := s.Archive(ctx, tx, actor, wfID); return err })
	if problem(t, err).Status != http.StatusNotFound {
		t.Fatalf("missing: %v", err)
	}
	a.DenyAtoms("workflow.edit")
	m.found = true
	err = run(t, func(ctx context.Context, tx db.Tx) error { _, err := s.Archive(ctx, tx, actor, wfID); return err })
	if problem(t, err).Status != http.StatusForbidden || m.row.ArchivedAt != nil {
		t.Fatalf("denied: %v", err)
	}
}

func TestDiscardNeedsAnOpenDraft(t *testing.T) {
	m := newMem()
	s := service(t, m, &testkit.Authorizer{})
	err := run(t, func(ctx context.Context, tx db.Tx) error { return s.Discard(ctx, tx, actor, wfID) })
	if problem(t, err).Status != http.StatusNotFound || len(m.discarded) != 0 {
		t.Fatalf("no draft: %v", err)
	}
	m.hasDraft, m.draft.Status, m.draft.ID = true, "open", wsID
	if err = run(t, func(ctx context.Context, tx db.Tx) error { return s.Discard(ctx, tx, actor, wfID) }); err != nil || len(m.discarded) != 1 {
		t.Fatalf("discard: %v %v", err, m.discarded)
	}
	m.draft.Status = "published"
	err = run(t, func(ctx context.Context, tx db.Tx) error { _, err := s.Validate(ctx, tx, actor, wfID); return err })
	if problem(t, err).Status != http.StatusNotFound || len(m.validated) != 0 {
		t.Fatalf("published draft is not open: %v", err)
	}
}

func TestGateTypesAvailabilityFollowsThePlan(t *testing.T) {
	m := newMem()
	ent := "required_fields_plus"
	m.gates = []lifecycle.GateType{{Key: "comment_required"}, {Key: "pr_merged", RequiresEntitlement: &ent}, {Key: "role_in"}}
	s := service(t, m, &testkit.Authorizer{})
	var got []lifecycle.GateType
	if err := run(t, func(ctx context.Context, tx db.Tx) (err error) { got, err = s.GateTypes(ctx, tx, actor); return }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Available || got[1].Available {
		t.Fatalf("gate types %+v: role_in is not a gate type, the plan check decides Available", got)
	}
	m.plan[ent] = true
	_ = run(t, func(ctx context.Context, tx db.Tx) (err error) { got, err = s.GateTypes(ctx, tx, actor); return })
	if !got[1].Available {
		t.Fatal("entitled")
	}
}

func TestNewRejectsMissingPorts(t *testing.T) {
	if _, err := lifecycle.New(lifecycle.Deps{}); !errors.Is(err, lifecycle.ErrBadDeps) {
		t.Fatalf("err %v", err)
	}
}
