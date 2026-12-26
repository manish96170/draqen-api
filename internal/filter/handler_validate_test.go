package filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func validate(t *testing.T, s *testkit.Server, a testkit.TestActor, body any) (int, filter.ValidateResponse) {
	t.Helper()
	r := s.Do(t, a, "POST", "/v1/filters/validate", body)
	var out filter.ValidateResponse
	if r.Status == http.StatusOK {
		r.JSON(t, &out)
	}
	return r.Status, out
}

func TestValidateOKReturnsNormalForm(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	code, out := validate(t, s, me, map[string]any{"entity_type": "issue", "filter": map[string]any{"and": []any{map[string]any{"priority": map[string]any{"eq": 1}}}}})
	if code != 200 || !out.Valid || len(out.Problems) != 0 || out.Filter == nil {
		t.Fatalf("%d %+v", code, out)
	}
	if _, nested := out.Filter["and"]; nested {
		t.Errorf("single-element and was not flattened: %v", out.Filter)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	code, out := validate(t, s, me, map[string]any{"entity_type": "issue", "filter": map[string]any{"nosuch": map[string]any{"eq": 1}, "other": map[string]any{"eq": 1}, "priority": map[string]any{"eq": "x"}}})
	if code != 200 || out.Valid || len(out.Problems) < 3 || out.Filter != nil {
		t.Fatalf("%d %+v", code, out)
	}
	for _, p := range out.Problems {
		if !strings.HasPrefix(p.Code, "filter.") || p.Args["path"] == "" {
			t.Errorf("%+v", p)
		}
	}
}

func TestValidateHiddenFieldsAndAtoms(t *testing.T) {
	gate := &testkit.Authorizer{}
	gate.DenyAtoms("customer.financial.read")
	s := server(t, gate)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	_, hidden := validate(t, s, me, map[string]any{"entity_type": "customer", "filter": map[string]any{"arr_cents": map[string]any{"gt": 1}}})
	if hidden.Valid || len(hidden.Problems) != 1 || hidden.Problems[0].Code != filter.CodeFieldForbidden {
		t.Fatalf("%+v", hidden)
	}
	_, ok := validate(t, s, s.Member(t, s.Workspace("beta", "active"), "internal"), map[string]any{"entity_type": "customer", "filter": map[string]any{"name": map[string]any{"eq": "x"}}})
	if !ok.Valid {
		t.Errorf("%+v", ok)
	}
}

func TestValidateCustomFieldVisibility(t *testing.T) {
	s := serverWith(t, &testkit.Authorizer{}, fakeDefs{{Key: "area", Type: "text"}, {Key: "old", Type: "text", Archived: true}})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	filt := func(k string) any {
		return map[string]any{"entity_type": "issue", "filter": map[string]any{filter.CustomPrefix + k: map[string]any{"eq": "x"}}}
	}
	if _, o := validate(t, s, me, filt("area")); !o.Valid {
		t.Errorf("visible: %+v", o)
	}
	for _, k := range []string{"old", "missing"} {
		_, o := validate(t, s, me, filt(k))
		if o.Valid || len(o.Problems) != 1 || o.Problems[0].Code != filter.CodeUnknownField {
			t.Errorf("%s: %+v", k, o)
		}
	}
	cu := s.Member(t, s.Workspace("gamma", "active"), "customer")
	_, o := validate(t, s, cu, filt("area"))
	if o.Valid || o.Problems[0].Code != filter.CodeUnknownField {
		t.Errorf("a customer must not learn that a custom field exists: %+v", o)
	}
}

func TestValidateLimitsAndBadBodies(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	var deep any = map[string]any{"priority": map[string]any{"eq": 1}}
	for i := 0; i < 8; i++ {
		deep = map[string]any{"and": []any{deep}}
	}
	_, o := validate(t, s, me, map[string]any{"entity_type": "issue", "filter": deep})
	if o.Valid || o.Problems[0].Code != filter.CodeTooDeep {
		t.Errorf("%+v", o)
	}
	many := make([]any, 60)
	for i := range many {
		many[i] = map[string]any{"priority": map[string]any{"eq": 1}}
	}
	_, o = validate(t, s, me, map[string]any{"entity_type": "issue", "filter": map[string]any{"and": many}})
	if o.Valid {
		t.Errorf("60 comparators accepted: %+v", o)
	}
	for name, body := range map[string]any{
		"no filter":   map[string]any{"entity_type": "issue"},
		"null filter": `{"entity_type":"issue","filter":null}`,
		"bad entity":  map[string]any{"entity_type": "x", "filter": map[string]any{}},
		"array":       map[string]any{"entity_type": "issue", "filter": []any{}},
		"unknown key": map[string]any{"entity_type": "issue", "filter": map[string]any{}, "z": 1},
		"nul in key":  `{"entity_type":"issue","filter":{"a\u0000b":{"eq":1}}}`,
	} {
		r := s.Do(t, me, "POST", "/v1/filters/validate", body)
		if name == "nul in key" {
			if r.Status != 200 {
				t.Errorf("%s: %d", name, r.Status)
			}
			continue
		}
		if r.Status != 400 {
			t.Errorf("%s: %d %.200s", name, r.Status, r.Body)
		}
	}
	if r := s.Do(t, me, "POST", "/v1/filters/validate", strings.Repeat(" ", 200<<10)); r.Status != 413 {
		t.Errorf("oversize: %d", r.Status)
	}
	if r := s.Do(t, testkit.TestActor{}, "POST", "/v1/filters/validate", map[string]any{"entity_type": "issue", "filter": map[string]any{}}); r.Status != 401 {
		t.Errorf("anonymous: %d", r.Status)
	}
}

func TestValidateLocalCompleteHint(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	_, a := validate(t, s, me, map[string]any{"entity_type": "issue", "filter": map[string]any{"priority": map[string]any{"eq": 1}}})
	_, b := validate(t, s, me, map[string]any{"entity_type": "issue", "filter": map[string]any{"search": map[string]any{"contains": "x"}}})
	if !a.LocalCompleteHint || b.LocalCompleteHint {
		t.Errorf("hints %v %v", a.LocalCompleteHint, b.LocalCompleteHint)
	}
}
