package main

import "github.com/manish96170/draqen-api/internal/platform/router"

// Meta carries the x-* extensions that router.Route (frozen) has no field for.
type Meta struct {
	OperationID, Method, Pattern string
	VisibilityEntity             string // x-visibility.entity
	VisibilityAtom               string // x-visibility.atom
	Audit                        string // x-audit: "", log or security
	WriteEnvelope                string // x-write-envelope: "", issue-family or bare
	Slice                        string // x-slice
	MintsSecret                  bool   // x-mints-secret
	RevealOnce                   bool   // x-reveal-once
	IdempotentClaimOnly          bool   // x-idempotent: claim-only
	EscalationCheck              bool   // x-escalation-check
	DeprecatedSince              string // x-draqen-deprecated.since
	DeprecatedSunset             string // x-draqen-deprecated.sunset
	DeprecatedReplacement        string // x-draqen-deprecated.replacement
}

// Entry is one parsed operation.
type Entry struct {
	Route router.Route
	Meta  Meta
}

const (
	defaultBodyLimit = 1 << 20
	defaultTimeoutMS = 25000
)

var methods = []string{"get", "put", "post", "delete", "patch"}

var knownExt = map[string]bool{
	"x-permissions": true, "x-permission": true, "x-entitlement": true, "x-cost": true,
	"x-rate-cost": true, "x-idempotent": true, "x-module": true, "x-auth": true,
	"x-body-limit": true, "x-timeout-ms": true, "x-pin": true, "x-visibility": true,
	"x-audit": true, "x-write-envelope": true, "x-slice": true, "x-mints-secret": true,
	"x-reveal-once": true, "x-escalation-check": true, "x-draqen-deprecated": true,
}
