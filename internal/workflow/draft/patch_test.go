package draft_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

type fakeDrafts struct {
	d             config.Draft
	saved, opened int
}

func (f *fakeDrafts) Open(context.Context, db.Tx, config.Subject, uuid.UUID) (config.Draft, error) {
	f.opened++
	return f.d, nil
}

func (f *fakeDrafts) Save(_ context.Context, _ db.Tx, _ uuid.UUID, doc json.RawMessage, ev int, _ uuid.UUID) (config.Draft, error) {
	if ev != f.d.Version {
		return config.Draft{}, errors.New("stale")
	}
	f.saved++
	f.d.Document, f.d.Version = doc, f.d.Version+1
	return f.d, nil
}

type fakeLive struct{}

func (fakeLive) PublishedStatuses(context.Context, db.Querier, uuid.UUID, uuid.UUID) (map[uuid.UUID]bool, error) {
	return map[uuid.UUID]bool{id(2): true}, nil
}

func (fakeLive) CompletedPlans(context.Context, db.Querier, uuid.UUID, uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return map[uuid.UUID]uuid.UUID{id(50): id(2)}, nil
}

func txCtx() context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: id(1000)})
}

func TestPatchService(t *testing.T) {
	raw, _ := draft.Encode(base(t))
	fd := &fakeDrafts{d: config.Draft{ID: id(9), Version: 4, Document: raw}}
	svc, err := draft.New(allowAll{}, fd, fakeLive{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := draft.PatchInput{WorkflowID: id(8), ExpectedVersion: 4, Ops: []draft.Op{op("status.update", m{"id": id(2), "color": "#112233"})}}
	res, err := svc.Patch(txCtx(), nil, in)
	if err != nil || res.Draft.Version != 5 || res.Doc.Statuses[1].Color != "#112233" {
		t.Fatalf("%v %+v", err, res)
	}
	in.ExpectedVersion = 4
	_, err = svc.Patch(txCtx(), nil, in)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict || !errors.Is(err, draft.ErrStaleVersion) || fd.saved != 1 {
		t.Fatalf("stale must be 409 and save nothing: %v", err)
	}
	in = draft.PatchInput{WorkflowID: id(8), ExpectedVersion: 5, Ops: []draft.Op{
		op("status.update", m{"id": id(2), "color": "#445566"}), op("status.remove", m{"id": id(2)})}}
	_, err = svc.Patch(txCtx(), nil, in)
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed || ae.Status != 422 || ae.Fields[0].Path != "/ops/1/args/plan_id" || fd.saved != 1 {
		t.Fatalf("batch is atomic and names the op: %v", err)
	}
	in.Ops = []draft.Op{op("status.remove", m{"id": id(2), "plan_id": id(50)})}
	if res, err = svc.Patch(txCtx(), nil, in); err != nil || len(res.Doc.Deletions) != 1 {
		t.Fatalf("%v", err)
	}
	in.Ops = nil
	if _, err = svc.Patch(txCtx(), nil, in); err == nil {
		t.Fatal("empty batch")
	}
	if _, err = svc.Patch(context.Background(), nil, draft.PatchInput{Ops: []draft.Op{op("status.bogus", m{})}}); err == nil {
		t.Fatal("no tx context")
	}
	if _, err = draft.New(nil, nil, nil, nil); !errors.Is(err, draft.ErrBadDeps) {
		t.Fatal("deps")
	}
}

type allowAll struct{ authz.Authorizer }

func (allowAll) Require(context.Context, reqctx.Actor, string, authz.Scope, bool) error { return nil }
