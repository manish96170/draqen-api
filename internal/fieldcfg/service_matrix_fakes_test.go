package fieldcfg_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type fakeStore struct {
	fieldcfg.Store
	rows     []fieldcfg.LiveRow
	draft    *fieldcfg.DraftInfo
	scopeOK  bool
	order    *[]string
	wrote    fieldcfg.Plan
	missing  int
	countErr error
}

func (f *fakeStore) note(s string) { *f.order = append(*f.order, s) }
func (f *fakeStore) Rows(context.Context, db.Querier, uuid.UUID) ([]fieldcfg.LiveRow, error) {
	f.note("read")
	return f.rows, nil
}
func (f *fakeStore) Defs(context.Context, db.Querier, uuid.UUID) ([]fieldcfg.DefInfo, error) {
	f.note("read")
	return []fieldcfg.DefInfo{{CustomDef: fieldcfg.CustomDef{ID: fid, Key: "env", Type: "text"}}}, nil
}
func (f *fakeStore) ScopeExists(context.Context, db.Querier, uuid.UUID, fieldcfg.ScopeRef) (bool, error) {
	f.note("read")
	return f.scopeOK, nil
}
func (f *fakeStore) DraftOf(context.Context, db.Querier, uuid.UUID) (fieldcfg.DraftInfo, bool, error) {
	f.note("read")
	if f.draft == nil {
		return fieldcfg.DraftInfo{}, false, nil
	}
	return *f.draft, true, nil
}
func (f *fakeStore) LockDraft(ctx context.Context, _ db.Tx, ws uuid.UUID) (fieldcfg.DraftInfo, bool, error) {
	return f.DraftOf(ctx, nil, ws)
}
func (f *fakeStore) Version(context.Context, db.Querier, uuid.UUID, int) (fieldcfg.VersionRow, bool, error) {
	f.note("read")
	return fieldcfg.VersionRow{Number: 2, Snapshot: json.RawMessage(`{"v":1,"field_configs":[],"backfills":[]}`)}, true, nil
}
func (f *fakeStore) Epoch(context.Context, db.Querier, uuid.UUID) (int64, error) { return 7, nil }
func (f *fakeStore) Exist(_ context.Context, _ db.Querier, _ uuid.UUID, kind string, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}
func (f *fakeStore) CountMissing(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID, *uuid.UUID, int) (int, error) {
	return f.missing, f.countErr
}
func (f *fakeStore) Write(_ context.Context, _ db.Tx, _ uuid.UUID, p fieldcfg.Plan) error {
	f.wrote = p
	return nil
}
func (f *fakeStore) Refs(context.Context, db.Tx, uuid.UUID, fieldcfg.Plan, fieldcfg.Facts) error {
	return nil
}

type okDefaults struct{}

func (okDefaults) Check(context.Context, db.Querier, uuid.UUID, fieldcfg.FieldFact, json.RawMessage) (string, error) {
	return "", nil
}
func (okDefaults) OptionArchived(context.Context, db.Querier, uuid.UUID, fieldcfg.FieldFact, uuid.UUID) (bool, bool, error) {
	return true, false, nil
}

type noJobs struct{}

func (noJobs) EnqueueRecompute(context.Context, db.Tx, uuid.UUID) error { return nil }

type fakeAuthz struct {
	authz.Authorizer
	order *[]string
	deny  map[string]bool
	asked []string
}

func (a *fakeAuthz) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	*a.order = append(*a.order, "authz")
	a.asked = append(a.asked, atom)
	if a.deny[atom] {
		return errors.New("denied")
	}
	return nil
}

type fakeEngine struct {
	opened, saved, direct int
	savedDoc              json.RawMessage
}

func (e *fakeEngine) Open(context.Context, db.Tx, config.Subject, uuid.UUID) (config.Draft, error) {
	e.opened++
	return config.Draft{ID: uuid.New(), Version: 3}, nil
}
func (e *fakeEngine) Save(_ context.Context, _ db.Tx, id uuid.UUID, doc json.RawMessage, v int, _ uuid.UUID) (config.Draft, error) {
	e.saved++
	e.savedDoc = doc
	return config.Draft{ID: id, Version: v + 1}, nil
}
func (e *fakeEngine) Publish(context.Context, db.Tx, uuid.UUID, string, uuid.UUID) (config.Version, error) {
	return config.Version{Number: 9}, nil
}
func (e *fakeEngine) DirectPublish(context.Context, db.Tx, config.Subject, json.RawMessage, uuid.UUID) (config.Version, error) {
	e.direct++
	return config.Version{Number: 4}, nil
}
func (e *fakeEngine) Discard(context.Context, db.Tx, uuid.UUID, uuid.UUID) error { return nil }
func (e *fakeEngine) Restore(context.Context, db.Tx, config.Subject, int, uuid.UUID) (config.Draft, error) {
	return config.Draft{ID: uuid.New(), Version: 1, Document: json.RawMessage(`{"v":1,"field_configs":[],"backfills":[]}`)}, nil
}

type rig struct {
	svc   *fieldcfg.MatrixService
	st    *fakeStore
	az    *fakeAuthz
	eng   *fakeEngine
	order []string
}

func newRig(t *testing.T, plus bool) *rig {
	t.Helper()
	r := &rig{eng: &fakeEngine{}}
	r.st = &fakeStore{scopeOK: true, order: &r.order}
	r.az = &fakeAuthz{order: &r.order, deny: map[string]bool{}}
	ent := &testkit.Entitlements{Keys: map[string]bool{"draft_publish": plus}}
	dom, err := fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: r.st, Defaults: okDefaults{}, Jobs: noJobs{}, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	r.svc, err = fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: r.az, Engine: r.eng, Domain: dom, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var actor = reqctx.Actor{WorkspaceID: uuid.MustParse("00000000-0000-7000-8000-000000000001"), UserID: uuid.New()}

func cells() fieldcfg.CellsInput {
	return fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "workspace"}, Cells: []fieldcfg.CellPatch{{Field: "custom:env", Set: map[string]any{"is_visible": true}}}}
}
