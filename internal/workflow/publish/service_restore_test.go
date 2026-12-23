package publish_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestRestoreNeedsBothAtoms(t *testing.T) {
	for _, held := range [][]string{{}, {"config.version.restore"}, {"workflow.publish"}} {
		r := newSvcRig(t, true, held...)
		_, err := r.svc.Restore(txCtx(), nil, publish.RestoreInput{WorkflowID: id(1), Number: 2})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeForbidden || len(r.eng.restored) != 0 {
			t.Fatalf("held %v: %v", held, err)
		}
	}
}

func TestRestoreOpensDraftFromSnapshot(t *testing.T) {
	r := newSvcRig(t, true, "config.version.restore", "workflow.publish")
	r.eng.snap[2] = enc(t, baseDoc())
	d, err := r.svc.Restore(txCtx(), nil, publish.RestoreInput{WorkflowID: id(1), Number: 2})
	if err != nil || d.ID != id(61) || len(r.eng.restored) != 1 || r.eng.restored[0] != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	if len(r.eng.published) != 0 || len(r.st.wrote) != 0 {
		t.Fatal("restore publishes nothing and writes no workflow row")
	}
}

func TestRestoreRefusesDeletedStatus(t *testing.T) {
	r := newSvcRig(t, true, "config.version.restore", "workflow.publish")
	old := baseDoc()
	old.Statuses = append(old.Statuses, st(9, "started", false, "z"))
	r.eng.snap[2] = enc(t, old)
	r.st.states[id(9)] = publish.StatusState{Workflow: id(1), Deleted: true, Planned: true}
	_, err := r.svc.Restore(txCtx(), nil, publish.RestoreInput{WorkflowID: id(1), Number: 2})
	var ae *apperr.Error
	if !errors.As(err, &ae) || len(ae.Fields) != 1 || ae.Fields[0].Code != publish.CodeRestoreDeleted || ae.Status != 422 {
		t.Fatalf("%v", err)
	}
	r.st.states[id(9)] = publish.StatusState{Workflow: id(1), Deleted: true}
	if _, err := r.svc.Restore(txCtx(), nil, publish.RestoreInput{WorkflowID: id(1), Number: 2}); err != nil {
		t.Fatalf("a soft-deleted status not referenced by a plan may return: %v", err)
	}
	if _, err := r.svc.Restore(txCtx(), nil, publish.RestoreInput{WorkflowID: id(1), Number: 0}); err == nil {
		t.Fatal("version 0 is not found")
	}
}

func TestPatchDirectBelowPlus(t *testing.T) {
	r := newSvcRig(t, false, "workflow.edit")
	op := draft.Op{Op: draft.OpStatusUpdate, Args: []byte(`{"id":"` + id(2).String() + `","color":"#0A0B0C"}`)}
	res, err := r.svc.PatchDirect(txCtx(), nil, publish.DirectInput{WorkflowID: id(1), Ops: []draft.Op{op}})
	if err != nil || res.Number != 4 || len(r.eng.direct) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	next, _ := draft.Decode(r.eng.direct[0])
	if next.Statuses[1].Color != "#0A0B0C" {
		t.Fatalf("the op must be applied to the live snapshot: %+v", next.Statuses[1])
	}
	bad := draft.Op{Op: draft.OpStatusUpdate, Args: []byte(`{"id":"` + id(99).String() + `","color":"#0A0B0C"}`)}
	if _, err := r.svc.PatchDirect(txCtx(), nil, publish.DirectInput{WorkflowID: id(1), Ops: []draft.Op{bad}}); err == nil || len(r.eng.direct) != 1 {
		t.Fatal("an op error publishes nothing")
	}
}

func TestPatchDirectAtomsAndPlan(t *testing.T) {
	r := newSvcRig(t, false)
	op := draft.Op{Op: draft.OpStatusUpdate, Args: []byte(`{"id":"` + id(2).String() + `","color":"#0A0B0C"}`)}
	if _, err := r.svc.PatchDirect(txCtx(), nil, publish.DirectInput{WorkflowID: id(1), Ops: []draft.Op{op}}); err == nil || len(r.eng.direct) != 0 {
		t.Fatal("workflow.edit is required")
	}
	r = newSvcRig(t, true, "workflow.edit")
	if _, err := r.svc.PatchDirect(txCtx(), nil, publish.DirectInput{WorkflowID: id(1), Ops: []draft.Op{op}}); !errors.Is(err, publish.ErrUseDraft) || len(r.eng.direct) != 0 {
		t.Fatalf("a plan with draft_publish must go through the draft: %v", err)
	}
	if _, err := r.svc.PatchDirect(txCtx(), nil, publish.DirectInput{WorkflowID: id(1)}); err == nil {
		t.Fatal("no ops")
	}
}

func TestVersionsNeedReadAtom(t *testing.T) {
	r := newSvcRig(t, true)
	if _, err := r.svc.ListVersions(txCtx(), nil, reqActor(), id(1), 10, 0); err == nil {
		t.Fatal("config.version.read is required")
	}
	if _, err := r.svc.GetVersion(txCtx(), nil, reqActor(), id(1), 1); err == nil {
		t.Fatal("config.version.read is required")
	}
	r = newSvcRig(t, true, "config.version.read")
	for _, first := range []int{0, 101} {
		if _, err := r.svc.ListVersions(txCtx(), nil, reqActor(), id(1), first, 0); err == nil {
			t.Fatalf("first %d", first)
		}
	}
}
