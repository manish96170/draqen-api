package fieldshttp_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fields"
	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

type allow struct{ authz.Authorizer }

func (allow) Require(context.Context, reqctx.Actor, string, authz.Scope, bool) error { return nil }

type none struct{}

func (none) Get(_ context.Context, _ db.Querier, _ uuid.UUID, id uuid.UUID, _ bool) (fields.Def, error) {
	return fields.Def{ID: &id, Field: "custom:env", Kind: "custom", Key: "env", Type: "select", EntityType: "issue", NameI18n: map[string]string{"en": "Env"}, TypeConfig: []byte(`{}`), Version: 1}, nil
}
func (none) List(context.Context, db.Querier, uuid.UUID, fields.ListQuery, string, uuid.UUID, int) ([]fields.Def, error) {
	return nil, nil
}
func (none) CountLive(context.Context, db.Querier, uuid.UUID) (int, error)      { return 0, nil }
func (none) LastSortKey(context.Context, db.Querier, uuid.UUID) (string, error) { return "", nil }
func (none) Insert(context.Context, db.Querier, uuid.UUID, uuid.UUID, fields.Def) (bool, error) {
	return true, nil
}
func (none) Update(context.Context, db.Querier, uuid.UUID, fields.Def) error           { return nil }
func (none) SetArchived(context.Context, db.Querier, uuid.UUID, uuid.UUID, bool) error { return nil }
func (none) Options(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID][]fields.Option, error) {
	return nil, nil
}
func (none) InsertOption(context.Context, db.Querier, uuid.UUID, uuid.UUID, fields.Option) error {
	return nil
}
func (none) UpdateOption(context.Context, db.Querier, uuid.UUID, fields.Option) error { return nil }
func (none) LockingJob(context.Context, db.Querier, uuid.UUID, uuid.UUID) (*uuid.UUID, error) {
	return nil, nil
}
func (none) CountValues(context.Context, db.Querier, uuid.UUID, fields.Def, int) (int, error) {
	return 0, nil
}
func (none) References(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]fields.Reference, error) {
	return nil, nil
}
func (none) Layers(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]fields.Layer, error) {
	return nil, nil
}
func (none) Bump(context.Context, db.Tx, uuid.UUID) error                      { return nil }
func (none) Emit(context.Context, db.Tx, events.Event) error                   { return nil }
func (none) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return nil }

type seal struct{}

func (seal) Seal(_ string, _, p []byte) (string, error)        { return string(p), nil }
func (seal) Open(_ string, _ []byte, t string) ([]byte, error) { return []byte(t), nil }

type doer struct{ base *url.URL }

func (d doer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// The three mounted operations of contract/fields-defs.yaml answer as the contract says for their derived example requests.
func TestDefsContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../../contract/fields-defs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 8 {
		t.Fatalf("operations = %d", n)
	}
	st := none{}
	svc, err := fields.New(fields.Deps{Authz: allow{}, Store: st, Bump: st, Emit: st, Limits: st, Cursors: seal{}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := fieldshttp.NewDefDeps(fieldshttp.DefDeps{DB: &testkit.DB{}, Gate: allow{}, Svc: svc})
	if err != nil {
		t.Fatal(err)
	}
	var routes []router.Route
	for _, r := range gen.Routes {
		if defsOps[r.OperationID] {
			r.Entitlement, r.Idempotent = "", false
			routes = append(routes, r)
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"listFields": fieldshttp.ListFields(d), "getField": fieldshttp.GetField(d),
		"getFieldUsage": fieldshttp.GetFieldUsage(d), "createField": fieldshttp.CreateField(d), "updateField": fieldshttp.PatchField(d),
		"putFieldOptions": fieldshttp.PutOptions(d), "archiveField": fieldshttp.ArchiveField(d), "restoreField": fieldshttp.RestoreField(d)}})
	u, _ := url.Parse(s.URL)
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}

var defsOps = map[string]bool{"listFields": true, "getField": true, "getFieldUsage": true, "createField": true, "updateField": true,
	"putFieldOptions": true, "archiveField": true, "restoreField": true}
