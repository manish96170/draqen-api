package main

import "testing"

func TestExtensionsParsed(t *testing.T) {
	e, p := parseOne(t, `x-module: things
      x-auth: bearer
      x-idempotent: true
      x-cost: {base: 2, per_item: 1.5, item_param: ids, includes: {labels: 1}}
      x-body-limit: 64KiB
      x-timeout-ms: 5000
      x-pin: slow
      x-audit: security
      x-write-envelope: bare
      x-slice: b
      x-mints-secret: true
      x-reveal-once: true
      x-escalation-check: true
      x-visibility: {entity: thing, atom: thing.read}
      x-draqen-deprecated: {since: "1.2", sunset: "2027-06-01", replacement: otherOp}`)
	if len(p.Errors) > 0 || len(p.Warnings) > 0 {
		t.Fatalf("unexpected problems: %+v", p)
	}
	r, m := e.Route, e.Meta
	if r.Pattern != "/v1/things/{id}" || r.Module != "things" || r.Auth != "bearer" || !r.Idempotent ||
		r.BodyLimit != 65536 || r.TimeoutMS != 5000 || r.Pin != "slow" || r.Entitlement != "" {
		t.Errorf("route: %+v", r)
	}
	if r.Cost.Base != 2 || r.Cost.PerItem != 1.5 || r.Cost.ItemParam != "ids" || r.Cost.Includes["labels"] != 1 {
		t.Errorf("cost: %+v", r.Cost)
	}
	if m.Audit != "security" || m.WriteEnvelope != "bare" || m.Slice != "b" || !m.MintsSecret || !m.RevealOnce ||
		!m.EscalationCheck || m.VisibilityEntity != "thing" || m.VisibilityAtom != "thing.read" ||
		m.DeprecatedSince != "1.2" || m.DeprecatedSunset != "2027-06-01" || m.DeprecatedReplacement != "otherOp" {
		t.Errorf("meta: %+v", m)
	}
}

func TestDefaults(t *testing.T) {
	e, p := parseOne(t, "")
	if len(p.Errors) > 0 {
		t.Fatal(p.Errors)
	}
	r := e.Route
	if r.Auth != "bearer" || r.BodyLimit != 1<<20 || r.TimeoutMS != 25000 || r.Idempotent {
		t.Errorf("defaults: %+v", r)
	}
}

func TestPermissionAliasWarns(t *testing.T) {
	p := &Problems{}
	doc := "paths:\n  /a:\n    get:\n      operationId: a\n      x-permission: a.read\n      x-entitlement: none\n"
	es := parseDoc("t.yaml", []byte(doc), "/v1", p)
	if len(p.Errors) > 0 || len(es) != 1 || es[0].Route.Permissions[0] != "a.read" {
		t.Fatalf("alias not accepted: %+v %+v", p, es)
	}
	if !hasMsg(p.Warnings, "x-permission is an alias") {
		t.Errorf("no warning: %v", p.Warnings)
	}
}

func TestRateCostAlias(t *testing.T) {
	e, p := parseOne(t, `x-rate-cost: "first*2"`)
	if len(p.Errors) > 0 || e.Route.Cost.ItemParam != "first" || e.Route.Cost.PerItem != 2 || !hasMsg(p.Warnings, "x-rate-cost") {
		t.Fatalf("%+v %+v", e.Route.Cost, p)
	}
	e, _ = parseOne(t, `x-rate-cost: 5`)
	if e.Route.Cost.Base != 5 {
		t.Errorf("base: %+v", e.Route.Cost)
	}
}

func TestInvalidExtensionsFail(t *testing.T) {
	for name, body := range map[string]string{
		"auth enum":   `x-auth: weird`,
		"audit enum":  `x-audit: loud`,
		"envelope":    `x-write-envelope: other`,
		"timeout":     `x-timeout-ms: 0`,
		"body limit":  `x-body-limit: lots`,
		"cost key":    `x-cost: {bogus: 1}`,
		"rate cost":   `x-rate-cost: "abc"`,
		"bool":        `x-mints-secret: yes please`,
		"visibility":  `x-visibility: {entity: thing}`,
		"deprecation": `x-draqen-deprecated: {sunset: later}`,
	} {
		if _, p := parseOne(t, body); len(p.Errors) == 0 {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestMissingPermissionsOnAuthenticatedOpFails(t *testing.T) {
	doc := "paths:\n  /a:\n    get:\n      operationId: a\n      x-entitlement: null\n"
	p := &Problems{}
	parseDoc("t.yaml", []byte(doc), "/v1", p)
	if !hasMsg(p.Errors, "x-permissions") {
		t.Errorf("errors: %v", p.Errors)
	}
}

func TestUnknownExtensionWarns(t *testing.T) {
	_, p := parseOne(t, `x-mystery: 1`)
	if len(p.Errors) > 0 || !hasMsg(p.Warnings, "x-mystery") {
		t.Errorf("%+v", p)
	}
}
