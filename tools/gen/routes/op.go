package main

import (
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// parseOp turns one OpenAPI operation into a route row and its extension metadata.
func parseOp(file, method, path, pattern string, op, doc map[string]any, ds *docSet, p *Problems) (Entry, bool) {
	loc := opLoc(file, method, path)
	before := len(p.Errors)
	var e Entry
	id, _ := str(op, "operationId")
	if id == "" {
		p.errf(loc, "operationId is required")
	}
	perms, hasPerms := permissions(op, loc, p)
	auth := enum(op, "x-auth", loc, p, "bearer", "public", "signed", "instance")
	if sec, ok := op["security"].([]any); auth == "" && ok && len(sec) == 0 {
		auth = "public"
	} else if auth == "" {
		auth = "bearer"
	}
	if (auth == "bearer" || auth == "instance") && (!hasPerms || len(perms) == 0) {
		p.errf(loc, "authenticated operation needs non-empty x-permissions")
	}
	permMode := permissionsMode(op, perms, auth, loc, p)
	idem, claimOnly := idempotent(op, method, loc, p)
	r := router.Route{
		Method: method, Pattern: pattern, OperationID: id, Auth: router.AuthMode(auth),
		Permissions: perms, Entitlement: entitlement(op, loc, p), Cost: cost(op, loc, p),
		Idempotent: idem,
		BodyLimit:  defaultBodyLimit, TimeoutMS: defaultTimeoutMS,
	}
	r.Module, _ = str(op, "x-module")
	r.Pin, _ = str(op, "x-pin")
	if v, ok := op["x-body-limit"]; ok {
		n, err := parseBytes(v)
		if err != nil {
			p.errf(loc, "%v", err)
		}
		r.BodyLimit = n
	}
	if v, ok := op["x-timeout-ms"]; ok {
		t, isInt := v.(int)
		if !isInt || t < 1 || t > 900000 {
			p.errf(loc, "x-timeout-ms must be an integer in 1..900000")
		}
		r.TimeoutMS = t
	}
	r.RequestSchema, r.ResponseSchemas = schemas(op, doc, file, ds, loc, p)
	m := Meta{OperationID: id, Method: method, Pattern: pattern, IdempotentClaimOnly: claimOnly, PermissionsMode: permMode}
	m.Audit = enum(op, "x-audit", loc, p, "log", "security")
	m.WriteEnvelope = enum(op, "x-write-envelope", loc, p, "issue-family", "bare")
	m.Slice, _ = str(op, "x-slice")
	m.MintsSecret = boolean(op, "x-mints-secret", loc, p)
	m.RevealOnce = boolean(op, "x-reveal-once", loc, p)
	m.EscalationCheck = boolean(op, "x-escalation-check", loc, p)
	visibility(op, &m, loc, p)
	deprecated(op, &m, loc, p)
	e.Route, e.Meta = r, m
	return e, len(p.Errors) == before
}
