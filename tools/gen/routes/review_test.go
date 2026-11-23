package main

import "testing"

func TestClaimOnlyIdempotentAccepted(t *testing.T) {
	e, p := parseOne(t, "x-idempotent: claim-only\n      x-reveal-once: true\n      x-mints-secret: true")
	if len(p.Errors) > 0 {
		t.Fatalf("errors: %v", p.Errors)
	}
	if !e.Route.Idempotent || !e.Meta.IdempotentClaimOnly || !e.Meta.RevealOnce {
		t.Errorf("route %+v meta %+v", e.Route, e.Meta)
	}
	if _, p := parseOne(t, "x-idempotent: sometimes"); len(p.Errors) == 0 {
		t.Error("other strings must fail")
	}
}

func TestIdempotentDefaultsByMethod(t *testing.T) {
	for method, want := range map[string]bool{"post": true, "patch": true, "get": false, "put": false, "delete": false} {
		doc := "paths:\n  /a:\n    " + method + ":\n      operationId: a\n      x-permissions: [a.write]\n      x-entitlement: null\n"
		p := &Problems{}
		es := parseDoc("t.yaml", []byte(doc), "/v1", p)
		if len(es) != 1 || es[0].Route.Idempotent != want {
			t.Errorf("%s: want %v got %+v %v", method, want, es, p.Errors)
		}
	}
	e, _ := parseOne(t, "x-idempotent: false")
	if e.Route.Idempotent {
		t.Error("explicit false must win")
	}
}

func TestUnknownExtensionIsError(t *testing.T) {
	for _, x := range []string{"x-reveal-onse: true", "x-rate-limit-cost: 5", "x-internal: true"} {
		if _, p := parseOne(t, x); !hasMsg(p.Errors, "unknown extension") {
			t.Errorf("%s: errors %v", x, p.Errors)
		}
	}
}

func TestEmptyPermissionAtomFails(t *testing.T) {
	for _, body := range []string{`x-permissions: ""`, `x-permissions: "  "`, `x-permissions: [" "]`, `x-permission: ""`} {
		doc := "paths:\n  /a:\n    get:\n      operationId: a\n      x-entitlement: null\n      " + body + "\n"
		p := &Problems{}
		if es := parseDoc("t.yaml", []byte(doc), "/v1", p); len(p.Errors) == 0 {
			t.Errorf("%q accepted: %+v", body, es)
		}
	}
}

func TestRateCostMustBeNonNegative(t *testing.T) {
	for _, v := range []string{`-3`, `"first*-2"`, `"1/object"`} {
		if _, p := parseOne(t, "x-rate-cost: "+v); len(p.Errors) == 0 {
			t.Errorf("%s accepted", v)
		}
	}
}

func TestSchemasExtraction(t *testing.T) {
	op := `x-module: m
      requestBody: {content: {application/json: {schema: {$ref: 'common.yaml#/components/schemas/Foo'}}}}
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: object}}}}
        "400": {description: bad, content: {application/problem+json: {schema: {$ref: 'common.yaml#/components/schemas/Problem'}}}}
        "429": {$ref: '#/components/responses/RateLimited'}
        "204": {description: none}`
	doc := "components:\n  responses:\n    RateLimited: {description: r, content: {application/problem+json: {schema: {$ref: '#/components/schemas/Problem'}}}}\n" +
		"paths:\n  /a:\n    post:\n      operationId: a\n      x-permissions: [a.write]\n      x-entitlement: null\n      " + op + "\n"
	p := &Problems{}
	es := parseDoc("t.yaml", []byte(doc), "/v1", p)
	if len(es) != 1 {
		t.Fatalf("errors %v", p.Errors)
	}
	r := es[0].Route
	if r.RequestSchema != "common.yaml#/components/schemas/Foo" {
		t.Errorf("request %q", r.RequestSchema)
	}
	want := "200:inline,400:common.yaml#/components/schemas/Problem,429:Problem"
	if r.ResponseSchemas != want {
		t.Errorf("responses %q want %q", r.ResponseSchemas, want)
	}
}

func TestGeneratedArtifactsExcluded(t *testing.T) {
	dir := t.TempDir()
	files := writeFilesIn(t, dir, map[string]string{"platform.yaml": frag("one", "/a"), "openapi.yaml": frag("one", "/a"), "openapi.public.yaml": frag("one", "/a")})
	_ = files
	got, err := expand(dir + "/*.yaml")
	if err != nil || len(got) != 1 {
		t.Errorf("got %v %v", got, err)
	}
}
