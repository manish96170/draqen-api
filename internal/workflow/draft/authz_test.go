package draft_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

type fakeAuthz struct {
	authz.Authorizer
	held  map[string]bool
	asked []string
}

func (f *fakeAuthz) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	f.asked = append(f.asked, atom)
	if f.held[atom] {
		return nil
	}
	return apperr.New(apperr.CodeForbidden, "")
}

func patchWith(t *testing.T, held []string, ops ...draft.Op) (*fakeDrafts, *fakeAuthz, error) {
	t.Helper()
	raw, _ := draft.Encode(base(t))
	fd := &fakeDrafts{d: config.Draft{ID: id(9), Version: 1, Document: raw}}
	fa := &fakeAuthz{held: map[string]bool{}}
	for _, h := range held {
		fa.held[h] = true
	}
	svc, err := draft.New(fa, fd, fakeLive{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Patch(txCtx(), nil, draft.PatchInput{WorkflowID: id(8), Ops: ops})
	return fd, fa, err
}

func TestPatchAuthorizationPerOpClass(t *testing.T) {
	trans := op("transition.upsert", m{"from_status_id": id(1), "to_status_id": id(2)})
	acl := op("acl.set", m{"transition_id": id(20), "access_mode": "everyone", "entries": []m{}})
	gate := op("gate.remove", m{"id": id(30)})
	sla := op("status.set_sla_pause", m{"id": id(2), "enabled": true})
	stat := op("status.update", m{"id": id(2), "color": "#010203"})
	for _, c := range []struct {
		name string
		op   draft.Op
		need string
	}{{"status", stat, ""}, {"transition", trans, "workflow.transitions.edit"}, {"acl", acl, "workflow.transitions.edit"},
		{"gate", gate, "gate.manage"}, {"sla", sla, "sla.policy.manage"}} {
		all := []string{"workflow.edit", "workflow.transitions.edit", "gate.manage", "sla.policy.manage"}
		if c.name == "acl" {
			c.op = op("acl.set", m{"transition_id": id(99), "access_mode": "everyone", "entries": []m{}})
		}
		if fd, _, err := patchWith(t, all, c.op); c.name != "acl" && (err != nil || fd.saved != 1) {
			t.Errorf("%s allowed: %v", c.name, err)
		}
		fd, fa, err := patchWith(t, nil, c.op)
		if !isForbidden(err) || fd.saved != 0 || len(fa.asked) != 1 {
			t.Errorf("%s without workflow.edit: %v", c.name, err)
		}
		if c.need == "" {
			continue
		}
		fd, _, err = patchWith(t, []string{"workflow.edit"}, c.op)
		if !isForbidden(err) || fd.saved != 0 {
			t.Errorf("%s without %s must be 403 and save nothing: %v", c.name, c.need, err)
		}
	}
}

func isForbidden(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeForbidden
}

func TestMixedBatchNeedsEveryAtomBeforeAnyMutation(t *testing.T) {
	ops := []draft.Op{op("status.update", m{"id": id(2), "color": "#010203"}), op("gate.remove", m{"id": id(30)})}
	fd, _, err := patchWith(t, []string{"workflow.edit"}, ops...)
	if !isForbidden(err) || fd.saved != 0 || fd.opened != 0 {
		t.Fatalf("check must precede the draft open: %v opened=%d", err, fd.opened)
	}
}

func TestNewRequiresAuthorizer(t *testing.T) {
	if _, err := draft.New(nil, &fakeDrafts{}, fakeLive{}, nil); !errors.Is(err, draft.ErrBadDeps) {
		t.Fatal("fail closed without authorizer")
	}
}
