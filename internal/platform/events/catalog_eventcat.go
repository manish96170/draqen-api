//go:build eventcat

package events

import "github.com/manish96170/draqen-api/internal/gen/eventcat"

// EventcatCatalogue adapts the generated catalogue (go run ./tools/gen/eventcat, output not committed). It is behind the eventcat
// build tag so a checkout that has not generated yet still builds; the process wiring (bootstrap) passes it to Configure.
func EventcatCatalogue() Catalogue {
	return func(t string) (CatEvent, bool) {
		e, ok := eventcat.Lookup(t)
		if !ok {
			return CatEvent{}, false
		}
		return CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit,
			Topics: append([]string(nil), e.Topics...)}, true
	}
}
