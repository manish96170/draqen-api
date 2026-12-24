package fieldshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

type mxStore struct{ fieldcfg.Store }

func (mxStore) Rows(context.Context, db.Querier, uuid.UUID) ([]fieldcfg.LiveRow, error) {
	return nil, nil
}
func (mxStore) Defs(context.Context, db.Querier, uuid.UUID) ([]fieldcfg.DefInfo, error) {
	return nil, nil
}
func (mxStore) ScopeExists(context.Context, db.Querier, uuid.UUID, fieldcfg.ScopeRef) (bool, error) {
	return true, nil
}
func (mxStore) DraftOf(context.Context, db.Querier, uuid.UUID) (fieldcfg.DraftInfo, bool, error) {
	return fieldcfg.DraftInfo{}, false, nil
}
func (mxStore) Epoch(context.Context, db.Querier, uuid.UUID) (int64, error) { return 1, nil }
func (mxStore) Exist(context.Context, db.Querier, uuid.UUID, string, []uuid.UUID) (map[uuid.UUID]bool, error) {
	return map[uuid.UUID]bool{}, nil
}
func (mxStore) CountMissing(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID, *uuid.UUID, int) (int, error) {
	return 0, nil
}
func (mxStore) Versions(context.Context, db.Querier, uuid.UUID, int, int) ([]fieldcfg.VersionRow, error) {
	return nil, nil
}

type mxDef struct{}

func (mxDef) Check(context.Context, db.Querier, uuid.UUID, fieldcfg.FieldFact, json.RawMessage) (string, error) {
	return "", nil
}

// The mounted operations of contract/fields-matrix.yaml answer as the contract says for their derived example requests.
func TestMatrixContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../../contract/fields-matrix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 3 {
		t.Fatalf("operations = %d", n)
	}
	ent := &testkit.Entitlements{}
	dom, err := fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: mxStore{}, Defaults: mxDefaults{}, Jobs: mxJobs{}, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: allow{}, Domain: dom, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	d, err := fieldshttp.NewMatrixDeps(fieldshttp.MatrixDeps{DB: &testkit.DB{}, Gate: allow{}, Svc: svc, Cursors: seal{}})
	if err != nil {
		t.Fatal(err)
	}
	var routes []router.Route
	for _, r := range gen.Routes {
		switch r.OperationID {
		case "getFieldConfigMatrix", "validateFieldConfigDraft", "listFieldConfigVersions":
			r.Entitlement, r.Idempotent = "", false
			routes = append(routes, r)
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"getFieldConfigMatrix": fieldshttp.GetFieldConfigMatrix(d), "validateFieldConfigDraft": fieldshttp.ValidateFieldConfigDraft(d),
		"listFieldConfigVersions": fieldshttp.ListFieldConfigVersions(d)}})
	u, _ := url.Parse(s.URL)
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}

type mxDefaults struct{ mxDef }

func (mxDefaults) OptionArchived(context.Context, db.Querier, uuid.UUID, fieldcfg.FieldFact, uuid.UUID) (bool, bool, error) {
	return false, false, nil
}

type mxJobs struct{}

func (mxJobs) EnqueueRecompute(context.Context, db.Tx, uuid.UUID) error { return nil }
