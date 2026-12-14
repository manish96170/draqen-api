package main

import (
	"bytes"
	"os"
	"testing"
)

func frag(id, path string) string {
	return "paths:\n  " + path + ":\n    get:\n      operationId: " + id +
		"\n      x-permissions: [a.read]\n      x-entitlement: null\n"
}

func TestDuplicateOperationIDFails(t *testing.T) {
	files := writeFiles(t, map[string]string{"a.yaml": frag("same", "/a"), "b.yaml": frag("same", "/b")})
	p := &Problems{}
	Load(files, "/v1", p)
	if !hasMsg(p.Errors, "duplicate operationId") {
		t.Errorf("errors: %v", p.Errors)
	}
}

func TestDuplicatePathFailsEvenWithRenamedParam(t *testing.T) {
	files := writeFiles(t, map[string]string{"a.yaml": frag("one", "/a/{id}"), "b.yaml": frag("two", "/a/{key}")})
	p := &Problems{}
	Load(files, "/v1", p)
	if !hasMsg(p.Errors, "duplicate path and method") {
		t.Errorf("errors: %v", p.Errors)
	}
}

func TestInvalidYAMLFailsWithFile(t *testing.T) {
	files := writeFiles(t, map[string]string{"bad.yaml": "paths: [unclosed"})
	p := &Problems{}
	Load(files, "/v1", p)
	if len(p.Errors) != 1 || !hasMsg(p.Errors, "bad.yaml") {
		t.Errorf("errors: %v", p.Errors)
	}
}

func TestOutputSortedAndDeterministic(t *testing.T) {
	m := map[string]string{"a.yaml": frag("zed", "/zed"), "b.yaml": frag("alpha", "/alpha")}
	var first []byte
	for i := 0; i < 5; i++ {
		files := writeFiles(t, m)
		if i%2 == 1 {
			files[0], files[1] = files[1], files[0]
		}
		p := &Problems{}
		es := Load(files, "/v1", p)
		if es[0].Route.OperationID != "alpha" {
			t.Fatalf("not sorted: %s", es[0].Route.Pattern)
		}
		out, err := Emit(es)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = out
		} else if !bytes.Equal(first, out) {
			t.Fatal("output differs between runs")
		}
	}
}

// The committed generated file must equal what the committed contract produces.
func TestCommittedOutputIsCurrent(t *testing.T) {
	p := &Problems{}
	files, err := expand("../../../contract/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	es := Load(files, "/v1", p)
	if len(p.Errors) > 0 {
		t.Fatal(p.Errors)
	}
	want, _ := Emit(es)
	got, err := os.ReadFile("../../../internal/gen/routes_gen.go")
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("internal/gen/routes_gen.go is stale (err=%v); run go run ./tools/gen/routes", err)
	}
	if len(es) < 2 || !hasOp(es, "getHealth") {
		t.Errorf("platform routes missing: %d", len(es))
	}
}

func hasOp(es []Entry, id string) bool {
	for _, e := range es {
		if e.Route.OperationID == id {
			return true
		}
	}
	return false
}
