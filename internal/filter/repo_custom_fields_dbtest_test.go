//go:build dbtest

package filter_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func uid(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

type rig struct {
	h       db.DB
	tdb     *testkit.TestDB
	ws, ws2 uuid.UUID
	gate    *testkit.Authorizer
	defs    filter.PgCustomFields
}

func newRig(t *testing.T) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: uid("ws1"), ws2: uid("ws2"), gate: &testkit.Authorizer{}}
	r.defs = filter.PgCustomFields{Gate: r.gate}
	for _, ws := range []uuid.UUID{r.ws, r.ws2} {
		tdb.OwnerExec(t, strings.ReplaceAll(seedSQL, ":WS:", ws.String()))
	}
	tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws2.String()+"', false); UPDATE custom_field_defs SET key = 'z_other' WHERE key = 'a_score'")
	return r
}

func (r *rig) list(t *testing.T, ws uuid.UUID, mt reqctx.MemberType, e filter.Entity) []filter.CustomFieldInfo {
	t.Helper()
	var out []filter.CustomFieldInfo
	err := r.h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, _ db.Tx) error {
		ctx = reqctx.WithActor(ctx, reqctx.Actor{WorkspaceID: ws, UserID: uid("u"), MemberType: mt, ActorType: "user"})
		var err error
		out, err = r.defs.List(ctx, e)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func keysOf(l []filter.CustomFieldInfo) string {
	k := []string{}
	for _, c := range l {
		k = append(k, c.Key)
	}
	return strings.Join(k, ",")
}

func TestPgCustomFieldsInternal(t *testing.T) {
	r := newRig(t)
	got := r.list(t, r.ws, "internal", filter.EntityIssue)
	if keysOf(got) != "a_score,b_area,e_edit" {
		t.Fatalf("keys %s (archived, hidden, file and concretely denied fields must be dropped, order by sort_key)", keysOf(got))
	}
	if strings.Join(got[1].Options, ",") != "one,two" {
		t.Errorf("options %v", got[1].Options)
	}
	for i := 0; i < 3; i++ {
		if keysOf(r.list(t, r.ws, "internal", filter.EntityIssue)) != "a_score,b_area,e_edit" {
			t.Fatal("order not deterministic")
		}
	}
	if keysOf(r.list(t, r.ws, "internal", filter.EntityProject)) != "p_only" {
		t.Error("project definitions")
	}
	if len(r.list(t, r.ws, "internal", filter.EntityCustomer)) != 0 {
		t.Error("customers have no custom fields")
	}
}

func TestPgCustomFieldsRLSIsolation(t *testing.T) {
	r := newRig(t)
	if keysOf(r.list(t, r.ws2, "internal", filter.EntityIssue)) != "z_other,b_area,e_edit" {
		t.Fatalf("workspace 2: %s", keysOf(r.list(t, r.ws2, "internal", filter.EntityIssue)))
	}
	if keysOf(r.list(t, r.ws, "internal", filter.EntityIssue)) != "a_score,b_area,e_edit" {
		t.Fatal("workspace 1 changed")
	}
}

func TestPgCustomFieldsCustomerGuestAndDeny(t *testing.T) {
	r := newRig(t)
	for _, mt := range []reqctx.MemberType{"customer", "guest", ""} {
		if l := r.list(t, r.ws, mt, filter.EntityIssue); len(l) != 0 {
			t.Errorf("%q sees %v", mt, l)
		}
	}
	r.gate.DenyAtoms("field.*.view")
	if l := r.list(t, r.ws, "internal", filter.EntityIssue); len(l) != 0 {
		t.Errorf("internal without field.*.view sees %v", l)
	}
}

func TestRegistryEndToEndListsSeededField(t *testing.T) {
	r := newRig(t)
	var routes []router.Route
	for _, rt := range gen.Routes {
		if rt.OperationID == "getFilterRegistry" {
			rt.Entitlement = ""
			routes = append(routes, rt)
		}
	}
	h := filter.GetFilterRegistry(filter.Deps{DB: r.h, Gate: r.gate, Defs: r.defs})
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{"getFilterRegistry": h}})
	ws := s.Workspace("alpha", "active")
	r.tdb.OwnerExec(t, strings.ReplaceAll(seedSQL, ":WS:", ws.ID.String()))
	for mt, want := range map[reqctx.MemberType]bool{"internal": true, "customer": false} {
		me := s.Member(t, ws, mt)
		res := s.Do(t, me, "GET", "/v1/filters/registry?entity_type=issue", nil)
		if res.Status != http.StatusOK {
			t.Fatalf("%s: %d %s", mt, res.Status, res.Body)
		}
		var reg filter.RegistryResponse
		res.JSON(t, &reg)
		got := map[string]bool{}
		for _, f := range reg.Fields {
			got[f.Key] = true
		}
		if got["custom_fields.a_score"] != want || got["custom_fields.b_area"] != want || got["custom_fields.x_old"] || got["custom_fields.s_secret"] || got["custom_fields.h_hidden"] {
			t.Errorf("%s: custom entries wrong: %v", mt, got)
		}
	}
}

func TestPgCustomFieldsConcreteDenyWinsOverWildcardAllow(t *testing.T) {
	r := newRig(t)
	for _, c := range r.list(t, r.ws, "internal", filter.EntityIssue) {
		if c.Key == "s_secret" {
			t.Fatal("field.s_secret.view is denied but the definition is listed")
		}
	}
	if !strings.Contains(keysOf(r.list(t, r.ws, "internal", filter.EntityIssue)), "a_score") {
		t.Fatal("other fields must stay")
	}
}
