package main

import (
	"strings"
	"testing"
)

const designedDoc = `openapi: 3.1.0
x-draqen-stability: designed
paths:
  /v1/things:
    get:
      operationId: listThings
      x-permissions: [thing.read]
      x-entitlement: null
      responses: {"200": {description: ok}}
`

// A designed fragment is validated like any other but emits no route, because the router refuses to boot with a route that has no handler.
func TestDesignedFragmentIsCheckedNotEmitted(t *testing.T) {
	p := &Problems{}
	if es := parseDoc("t.yaml", []byte(designedDoc), "/v1", p); len(es) != 0 || len(p.Errors) > 0 {
		t.Fatalf("entries %d, problems %v", len(es), p.Errors)
	}
	p = &Problems{}
	parseDoc("t.yaml", []byte(strings.Replace(designedDoc, "x-entitlement: null\n", "", 1)), "/v1", p)
	if len(p.Errors) == 0 {
		t.Fatal("a designed fragment must still fail on a missing x-entitlement")
	}
	p = &Problems{}
	parseDoc("t.yaml", []byte(strings.Replace(designedDoc, "x-entitlement: null", "x-entitlement: null\n      x-rate-cost: 3", 1)), "/v1", p)
	if len(p.Errors) == 0 {
		t.Fatal("a designed fragment must still reject a renamed extension")
	}
	p = &Problems{}
	if es := parseDoc("t.yaml", []byte(strings.Replace(designedDoc, "x-draqen-stability: designed\n", "", 1)), "/v1", p); len(es) != 1 {
		t.Fatalf("without the marker the route is emitted, got %d", len(es))
	}
}
