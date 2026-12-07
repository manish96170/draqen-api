package main

import (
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
	"x-internal": true, "x-draqen-paginated": true, "x-draqen-filter": true,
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

// normalise rejects renamed and unknown extensions and checks the shape of the canonical ones added by F00-U74.
func normalise(op map[string]any, loc string, p *Problems) {
	keys := make([]string, 0, len(op))
	for k := range op {
		if strings.HasPrefix(k, "x-") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if hint, ok := renamed[k]; ok {
			p.errf(loc, "%s was renamed: %s", k, hint)
		} else if why, ok := rejected[k]; ok {
			p.errf(loc, "unknown extension %s (%s)", k, why)
		} else if !knownExt[k] {
			p.errf(loc, "unknown extension %s (add it to the generator or remove it)", k)
		}
	}
	if v, ok := op["x-internal"]; ok {
		if _, isBool := v.(bool); !isBool {
			p.errf(loc, "x-internal must be a boolean")
		}
	}
	for _, k := range []string{"x-draqen-stability", "x-draqen-module", "x-alias-of", "x-age"} {
		if v, ok := op[k]; ok {
			if s, isStr := v.(string); !isStr || strings.TrimSpace(s) == "" {
				p.errf(loc, "%s must be a non-empty string", k)
			}
		}
	}
	if d, ok := op["deprecated"].(bool); ok && d {
		if _, has := op["x-draqen-deprecated"]; !has {
			p.errf(loc, "deprecated: true needs x-draqen-deprecated {since, sunset, replacement}")
		}
	}
}
