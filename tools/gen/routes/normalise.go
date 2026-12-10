package main

import (
	"sort"
	"strings"
)

// sink receives extension problems; the location is built only when a problem is kept.
type sink interface {
	report(at func() string, format string, a ...any)
}

func isExt(k string) bool {
	return len(k) > 1 && (k[0] == 'x' || k[0] == 'X') && k[1] == '-'
}

// knownExt is the canonical operation-level extension allow-list (B48-1, F00-U74).
var knownExt = map[string]bool{
	"x-permissions": true, "x-permissions-mode": true, "x-entitlement": true, "x-cost": true,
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

// normalise rejects renamed, unknown and mis-typed extensions on one object and checks the deprecation pairing.
func normalise(m map[string]any, at func() string, p sink) {
	var exts []string
	for k := range m {
		if isExt(k) {
			exts = append(exts, k)
		}
	}
	sort.Strings(exts)
	for _, k := range exts {
		if k != strings.ToLower(k) {
			p.report(at, "extension %s must be lower case (%s)", k, strings.ToLower(k))
			continue
		}
		if hint, ok := renamed[k]; ok {
			p.report(at, "%s was renamed: %s", k, hint)
		} else if why, ok := rejected[k]; ok {
			p.report(at, "unknown extension %s (%s)", k, why)
		} else if !knownExt[k] {
			p.report(at, "unknown extension %s (add it to the generator or remove it)", k)
		}
	}
	for _, k := range []string{"x-internal", "x-draqen-paginated"} {
		if v, ok := m[k]; ok {
			if _, isBool := v.(bool); !isBool {
				p.report(at, "%s must be a boolean", k)
			}
		}
	}
	for _, k := range textExt {
		if v, ok := m[k]; ok {
			if s, isStr := v.(string); !isStr || strings.TrimSpace(s) == "" {
				p.report(at, "%s must be a non-empty string", k)
			}
		}
	}
	if v, ok := m["x-error-codes"]; ok {
		if _, isMap := v.(map[string]any); !isMap {
			p.report(at, "x-error-codes must be a map of code to status")
		}
	}
	d, _ := m["deprecated"].(bool)
	_, hasMeta := m["x-draqen-deprecated"]
	if _, isOp := m["responses"]; isOp && d && !hasMeta {
		p.report(at, "deprecated: true needs x-draqen-deprecated {since, sunset, replacement}")
	}
	if hasMeta && !d {
		p.report(at, "x-draqen-deprecated needs deprecated: true")
	}
}
