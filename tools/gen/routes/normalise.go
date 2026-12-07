package main

import (
	"fmt"
	"sort"
	"strings"
)

// knownExt is the canonical operation-level extension allow-list (B48-1, F00-U74).
var knownExt = map[string]bool{
	"x-permissions": true, "x-entitlement": true, "x-cost": true,
	"x-idempotent": true, "x-module": true, "x-auth": true,
	"x-body-limit": true, "x-timeout-ms": true, "x-pin": true, "x-visibility": true,
	"x-audit": true, "x-write-envelope": true, "x-slice": true, "x-mints-secret": true,
	"x-reveal-once": true, "x-escalation-check": true, "x-draqen-deprecated": true,
	"x-internal": true, "x-error-codes": true, "x-draqen-paginated": true, "x-draqen-filter": true,
	"x-draqen-stability": true, "x-draqen-module": true, "x-alias-of": true, "x-age": true,
}

// renamed lists the names F00-U74 rewrote out of every fragment; they fail with the replacement.
var renamed = map[string]string{
	"x-permission": "use x-permissions (a list)",
	"x-rate-cost":  "use x-cost (an object, base replaces the integer)",
	"x-deprecated": "use the standard deprecated: true plus x-draqen-deprecated",
}

// rejected lists names that are deliberately not in the allow-list, with the reason.
var rejected = map[string]string{
	"x-rate-limit": "not accepted until R2-O5 is verified",
}

// textExt lists the extensions whose value is a non-empty string.
var textExt = []string{"x-draqen-stability", "x-draqen-module", "x-alias-of", "x-age", "x-draqen-filter"}

// nameMaps are the keys whose value maps names (not keywords) to objects, so their direct keys are not extension candidates.
var nameMaps = map[string]bool{
	"properties": true, "patternProperties": true, "$defs": true, "definitions": true, "schemas": true,
	"responses": true, "parameters": true, "examples": true, "requestBodies": true, "headers": true,
	"securitySchemes": true, "links": true, "callbacks": true, "pathItems": true, "paths": true,
	"webhooks": true, "content": true, "encoding": true, "mapping": true, "variables": true, "scopes": true,
	"dependentSchemas": true,
}

// literalKeys hold example payloads and defaults, never contract extensions.
var literalKeys = map[string]bool{"example": true, "examples": true, "default": true, "const": true, "enum": true, "value": true}

// normaliseDoc validates every extension key of a document: operations, nested callbacks and webhooks, and components.
func normaliseDoc(file string, doc map[string]any, p *Problems) {
	walkExt(doc, file, false, p)
}

func walkExt(node any, loc string, names bool, p *Problems) {
	switch t := node.(type) {
	case map[string]any:
		if !names {
			normalise(t, loc, p)
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !names && (literalKeys[k] || strings.HasPrefix(strings.ToLower(k), "x-")) {
				continue
			}
			walkExt(t[k], loc+" "+k, !names && nameMaps[k], p)
		}
	case []any:
		for i, v := range t {
			walkExt(v, fmt.Sprintf("%s[%d]", loc, i), false, p)
		}
	}
}

// normalise rejects renamed, unknown and mis-typed extensions on one object and checks the deprecation pairing.
func normalise(m map[string]any, loc string, p *Problems) {
	keys := make([]string, 0, len(m))
	for k := range m {
		if strings.HasPrefix(strings.ToLower(k), "x-") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k != strings.ToLower(k) {
			p.errf(loc, "extension %s must be lower case (%s)", k, strings.ToLower(k))
			continue
		}
		if hint, ok := renamed[k]; ok {
			p.errf(loc, "%s was renamed: %s", k, hint)
		} else if why, ok := rejected[k]; ok {
			p.errf(loc, "unknown extension %s (%s)", k, why)
		} else if !knownExt[k] {
			p.errf(loc, "unknown extension %s (add it to the generator or remove it)", k)
		}
	}
	for _, k := range []string{"x-internal", "x-draqen-paginated"} {
		if v, ok := m[k]; ok {
			if _, isBool := v.(bool); !isBool {
				p.errf(loc, "%s must be a boolean", k)
			}
		}
	}
	for _, k := range textExt {
		if v, ok := m[k]; ok {
			if s, isStr := v.(string); !isStr || strings.TrimSpace(s) == "" {
				p.errf(loc, "%s must be a non-empty string", k)
			}
		}
	}
	if v, ok := m["x-error-codes"]; ok {
		if _, isMap := v.(map[string]any); !isMap {
			p.errf(loc, "x-error-codes must be a map of code to status")
		}
	}
	d, _ := m["deprecated"].(bool)
	_, hasMeta := m["x-draqen-deprecated"]
	if _, isOp := m["responses"]; isOp && d && !hasMeta {
		p.errf(loc, "deprecated: true needs x-draqen-deprecated {since, sunset, replacement}")
	}
	if hasMeta && !d {
		p.errf(loc, "x-draqen-deprecated needs deprecated: true")
	}
}
