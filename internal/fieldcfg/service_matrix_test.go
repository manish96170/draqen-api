package fieldcfg_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/config"
)

func TestConstructorsRejectNil(t *testing.T) {
	if _, err := fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{}); err == nil {
		t.Fatal("nil authorizer accepted")
	}
	if _, err := fieldcfg.NewDomain(fieldcfg.DomainDeps{}); err == nil {
		t.Fatal("nil domain deps accepted")
	}
}

func TestPutCellsReadsThenOneAuthzThenWrite(t *testing.T) {
	r := newRig(t, true)
	if _, err := r.svc.PutCells(context.Background(), nil, actor, cells()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, s := range r.order {
		if s == "authz" {
			n++
			for _, p := range r.order[i+1:] {
				if p == "read" {
					t.Fatalf("a read follows the authz call: %v", r.order)
				}
			}
		}
	}
	if n != 1 || r.az.asked[0] != fieldcfg.AtomConfigEdit || r.eng.saved != 1 {
		t.Fatalf("authz %d %v saved %d", n, r.az.asked, r.eng.saved)
	}
}

func TestPutCellsDeniedWritesNothing(t *testing.T) {
	r := newRig(t, true)
	r.az.deny[fieldcfg.AtomConfigEdit] = true
	if _, err := r.svc.PutCells(context.Background(), nil, actor, cells()); err == nil || r.eng.opened != 0 || r.eng.saved != 0 {
		t.Fatalf("%v opened %d saved %d", err, r.eng.opened, r.eng.saved)
	}
}

func TestPutCellsUnknownScopeIsNotFoundAfterAuthz(t *testing.T) {
	r := newRig(t, true)
	r.st.scopeOK = false
	if _, err := r.svc.PutCells(context.Background(), nil, actor, cells()); err == nil || r.eng.saved != 0 {
		t.Fatalf("%v", err)
	}
}

func TestPutCellsStaleExpectedVersion(t *testing.T) {
	r := newRig(t, true)
	r.st.draft = &fieldcfg.DraftInfo{ID: uuid.New(), Version: 5, Doc: json.RawMessage(`{"v":1,"field_configs":[],"backfills":[]}`)}
	in := cells()
	in.ExpectedDraftVersion = 4
	_, err := r.svc.PutCells(context.Background(), nil, actor, in)
	if err == nil || !errors.Is(err, config.ErrStaleVersion) || r.eng.saved != 0 {
		t.Fatalf("%v", err)
	}
}

func TestBelowPlusPublishesDirectlyAndKeepsNoDraft(t *testing.T) {
	r := newRig(t, false)
	res, err := r.svc.PutCells(context.Background(), nil, actor, cells())
	if err != nil || !res.Published || res.Draft != nil || r.eng.direct != 1 || r.eng.opened != 0 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestBelowPlusValidationErrorPublishesNothing(t *testing.T) {
	r := newRig(t, false)
	in := cells()
	in.Cells = []fieldcfg.CellPatch{{Field: "builtin:title", Set: map[string]any{"is_visible": false}}}
	if _, err := r.svc.PutCells(context.Background(), nil, actor, in); err == nil || r.eng.direct != 0 {
		t.Fatalf("%v direct %d", err, r.eng.direct)
	}
}

func TestBelowPlusRefusesWhenAnOpenDraftExists(t *testing.T) {
	r := newRig(t, false)
	r.st.draft = &fieldcfg.DraftInfo{ID: uuid.New(), Version: 1, Doc: json.RawMessage(`{"v":1,"field_configs":[],"backfills":[]}`)}
	if _, err := r.svc.PutCells(context.Background(), nil, actor, cells()); err == nil || r.eng.direct != 0 {
		t.Fatalf("%v", err)
	}
}
