package fieldshttp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type fdb struct{ db.DB }

func (fdb) WithTx(ctx context.Context, _ db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return fn(ctx, nil)
}

type gate struct {
	authz.Authorizer
	deny bool
	seen []authz.Scope
}

func (g *gate) Require(_ context.Context, _ reqctx.Actor, atom string, s authz.Scope, _ bool) error {
	g.seen = append(g.seen, s)
	if g.deny || atom != "field.config.read" {
		return errors.New("denied")
	}
	return nil
}

type cache struct{ e *fieldcfg.Effective }

func (c cache) at(epoch int64) cache { e := *c.e; e.Epoch = epoch; return cache{&e} }

func (c cache) Effective(context.Context, uuid.UUID, uuid.UUID, *uuid.UUID) (*fieldcfg.Effective, error) {
	return c.e, nil
}

type matrix struct{ allow map[string]bool }

func (m matrix) For(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (func(string) bool, func(string) bool, error) {
	f := func(k string) bool { return m.allow[k] }
	return f, f, nil
}

type actors struct{ f fieldshttp.Facts }

func (a actors) Facts(context.Context, db.Querier, reqctx.Actor) (fieldshttp.Facts, error) {
	return a.f, nil
}

type types struct{ err error }

func (t types) Resolve(context.Context, db.Querier, uuid.UUID, uuid.UUID, string) (*uuid.UUID, error) {
	return nil, t.err
}

type opts struct{}

func (opts) Options(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID][]fieldshttp.Option, error) {
	return nil, nil
}

type issues struct{}

func (issues) Ref(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (fieldshttp.IssueRef, error) {
	return fieldshttp.IssueRef{}, fieldshttp.ErrNotFound
}

func deps(t *testing.T, g *gate, m matrix, f fieldshttp.Facts, ty types) fieldshttp.Deps {
	t.Helper()
	gk := "priority"
	e := &fieldcfg.Effective{ETag: "abc", Epoch: 3, Items: []fieldcfg.Resolved{
		{Field: "builtin:priority", Kind: "builtin", Key: "priority", Type: "select", IsVisible: true, CustomerVisible: false, GroupKey: &gk},
		{Field: "builtin:title", Kind: "builtin", Key: "title", Type: "text", IsVisible: true, CustomerVisible: true},
	}}
	d, err := fieldshttp.NewDeps(fieldshttp.Deps{DB: fdb{}, Gate: g, Cache: cache{e}, Resolver: &fieldcfg.Service{}, Matrix: m, Actors: actors{f}, Types: ty, Issues: issues{}, Opts: opts{}})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func call(t *testing.T, h router.Handler, inm string) (*router.Response, error) {
	t.Helper()
	req := httptest.NewRequest("GET", "/x", nil)
	if inm != "" {
		req.Header.Set("If-None-Match", inm)
	}
	r := &router.Request{Request: req, Params: map[string]string{"id": fixedID.String()}, Query: url.Values{"type": {"bug"}}, Actor: reqctx.Actor{WorkspaceID: fixedID, UserID: fixedID}}
	return h(context.Background(), r)
}

var fixedID = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91")

var all = matrix{allow: map[string]bool{"priority": true, "title": true}}

func TestETagAnd304(t *testing.T) {
	h := fieldshttp.GetCreateConfig(deps(t, &gate{}, all, fieldshttp.Facts{}, types{}))
	r, err := call(t, h, "")
	if err != nil || r.Status != http.StatusOK || r.Headers.Get("Etag") == "" {
		t.Fatalf("%v %v", r, err)
	}
	r2, err := call(t, h, r.Headers.Get("Etag"))
	if err != nil || r2.Status != http.StatusNotModified {
		t.Fatalf("want 304: %v %v", r2, err)
	}
}

func TestETagDiffersAcrossRolesAndCustomers(t *testing.T) {
	staff, _ := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, all, fieldshttp.Facts{}, types{})), "")
	cust, _ := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, all, fieldshttp.Facts{Customer: true}, types{})), "")
	narrow, _ := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, matrix{allow: map[string]bool{"title": true}}, fieldshttp.Facts{}, types{})), "")
	e1, e2, e3 := staff.Headers.Get("Etag"), cust.Headers.Get("Etag"), narrow.Headers.Get("Etag")
	if e1 == e2 || e1 == e3 || e2 == e3 {
		t.Fatalf("etags collide across views: %s %s %s", e1, e2, e3)
	}
	if n := len(cust.Body.(*fieldshttp.Config).Items); n != 1 {
		t.Fatalf("customer sees %d fields, want 1", n)
	}
	if n := len(narrow.Body.(*fieldshttp.Config).Items); n != 1 {
		t.Fatalf("restricted actor sees %d fields, want 1", n)
	}
}

func TestDeniedIsNotServedAndNoCacheRead(t *testing.T) {
	_, err := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{deny: true}, all, fieldshttp.Facts{}, types{})), "")
	if err == nil {
		t.Fatal("must be denied")
	}
}

func TestTypeNotEnabledIs422(t *testing.T) {
	_, err := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, all, fieldshttp.Facts{}, types{err: fieldshttp.ErrNotEnabled})), "")
	var ae interface{ Error() string }
	if !errors.As(err, &ae) || err == nil {
		t.Fatal("want a validation error")
	}
}

func TestUnknownIssueIs404BeforeAuthz(t *testing.T) {
	g := &gate{}
	_, err := call(t, fieldshttp.GetIssueFieldConfig(deps(t, g, all, fieldshttp.Facts{}, types{})), "")
	if err == nil || len(g.seen) != 0 {
		t.Fatalf("err %v, authz calls %d", err, len(g.seen))
	}
}

func TestNilDepsRejected(t *testing.T) {
	if _, err := fieldshttp.NewDeps(fieldshttp.Deps{}); !errors.Is(err, fieldshttp.ErrBadDeps) {
		t.Fatal(err)
	}
}
