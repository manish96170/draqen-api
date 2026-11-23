package router

import (
	"net/http"
	"reflect"
	"testing"
)

func TestLookup(t *testing.T) {
	tb, err := NewTable(testRoutes)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, path, op string
		params           map[string]string
		allow            []string
	}{
		{"GET", "/v1/things", "listThings", nil, nil},
		{"GET", "/v1/things/mine", "getMine", nil, nil},
		{"GET", "/v1/things/abc", "getThing", map[string]string{"id": "abc"}, nil},
		{"PATCH", "/v1/things/mine", "patchThing", map[string]string{"id": "mine"}, nil},
		{"GET", "/v1/things/a%2Fb", "getThing", map[string]string{"id": "a/b"}, nil},
		{"DELETE", "/v1/things", "", nil, []string{"GET", "POST"}},
		{"DELETE", "/v1/things/mine", "", nil, []string{"GET", "PATCH"}},
		{"GET", "/v1/things/", "", nil, nil},
		{"GET", "/v1/things/abc/extra", "", nil, nil},
		{"GET", "/v1/nothing", "", nil, nil},
		{"GET", "v1/things", "", nil, nil},
	}
	for _, c := range cases {
		rt, p, allow, err := tb.Lookup(c.method, c.path)
		if err != nil {
			t.Fatalf("%s %s: %v", c.method, c.path, err)
		}
		got := ""
		if rt != nil {
			got = rt.OperationID
		}
		if got != c.op || !reflect.DeepEqual(p, c.params) || !reflect.DeepEqual(allow, c.allow) {
			t.Errorf("%s %s: got %q %v %v", c.method, c.path, got, p, allow)
		}
	}
	if _, _, _, err := tb.Lookup("GET", "/v1/things/%zz"); err != ErrBadPath {
		t.Fatalf("bad escape err = %v", err)
	}
}

func TestNewTableRejects(t *testing.T) {
	bad := map[string][]Route{
		"dup route":    {{Method: "GET", Pattern: "/a", OperationID: "a"}, {Method: "GET", Pattern: "/a", OperationID: "b"}},
		"dup op":       {{Method: "GET", Pattern: "/a", OperationID: "a"}, {Method: "GET", Pattern: "/b", OperationID: "a"}},
		"param names":  {{Method: "GET", Pattern: "/a/{x}", OperationID: "a"}, {Method: "PUT", Pattern: "/a/{y}", OperationID: "b"}},
		"half param":   {{Method: "GET", Pattern: "/a/x{id}", OperationID: "a"}},
		"empty param":  {{Method: "GET", Pattern: "/a/{}", OperationID: "a"}},
		"no leading /": {{Method: "GET", Pattern: "a", OperationID: "a"}},
		"empty method": {{Pattern: "/a", OperationID: "a"}},
	}
	for name, rs := range bad {
		if _, err := NewTable(rs); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestMetaIndex(t *testing.T) {
	type m struct{ Op string }
	rs := []Route{{OperationID: "a"}, {OperationID: "b"}}
	get, err := MetaIndex(rs, []m{{"a"}, {"b"}}, func(x m) string { return x.Op })
	if got, ok := get("b"); err != nil || !ok || got.Op != "b" {
		t.Fatalf("got %v %v %v", got, ok, err)
	}
	if _, ok := get("zz"); ok {
		t.Fatal("unknown id found")
	}
	if _, err := MetaIndex(rs, []m{{"b"}, {"a"}}, func(x m) string { return x.Op }); err == nil {
		t.Fatal("misaligned meta accepted")
	}
	if _, err := MetaIndex(rs, []m{{"a"}}, func(x m) string { return x.Op }); err == nil {
		t.Fatal("short meta accepted")
	}
}

func BenchmarkLookup(b *testing.B) {
	tb, _ := NewTable(testRoutes)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tb.Lookup(http.MethodGet, "/v1/things/0190a1b2-0000-7000-8000-000000000001")
	}
}
