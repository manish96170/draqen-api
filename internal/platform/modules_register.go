// Package platform lists the modules a binary registers and supplies the generated catalogues Build needs (F00-U23).
package platform

import (
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/gen/permcat"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/router"
	ruleshttp "github.com/manish96170/draqen-api/internal/rules/http"
)

// eventCatalogue is set by modules_eventcat.go when built with the eventcat tag (the generated catalogue is behind that tag).
var eventCatalogue func() events.Catalogue

// Modules returns the modules every binary registers, in registration order. Each internal/<module>/module.go adds one line here when it
// lands; rules (F18-04) is the first.
func Modules() []bootstrap.Module { return []bootstrap.Module{ruleshttp.Module{}} }

// Wire fills the generated catalogues into base: the route table, the permission catalogue and, under the eventcat tag, the event
// catalogue. Fields the caller already set are kept.
func Wire(base bootstrap.Options) bootstrap.Options {
	if base.Routes == nil {
		base.Routes = router.Routes // set by the init of internal/gen, which this package links
	}
	gi := idempotency()
	if base.Idempotency.RevealOnce == nil {
		base.Idempotency.RevealOnce = gi.RevealOnce
	}
	if base.Idempotency.ClaimOnly == nil {
		base.Idempotency.ClaimOnly = gi.ClaimOnly
	}
	if base.AuthzCatalog == nil {
		base.AuthzCatalog = permcat.Registry{}
	}
	if base.Catalogue == nil && eventCatalogue != nil {
		base.Catalogue = eventCatalogue()
	}
	return base
}

// idempotency reads x-reveal-once and the claim-only extension of every operation from the generated route metadata.
func idempotency() router.IdempotencyOptions {
	reveal, claim := map[string]bool{}, map[string]bool{}
	for _, m := range gen.Meta {
		reveal[m.OperationID], claim[m.OperationID] = m.RevealOnce, m.IdempotentClaimOnly
	}
	return router.IdempotencyOptions{RevealOnce: func(op string) bool { return reveal[op] }, ClaimOnly: func(op string) bool { return claim[op] }}
}
