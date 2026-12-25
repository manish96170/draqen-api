package cycles

import (
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListSQLForTest exposes the live descending list statement for the plan test (dbtest, external package).
const ListSQLForTest = sqlListDesc

// WorkingDaysIn and EffectiveCapacity expose the RULE-17 arithmetic to the table tests.
var (
	WorkingDaysIn     = workingDaysIn
	EffectiveCapacity = effectiveCapacity
)

// ReplayRoutes is IdempotencyRoutes over a given store, for the replay tests on the in-memory store.
func ReplayRoutes(app *bootstrap.App, st Store, set CapacitySetting) map[string]router.IdemRoute {
	return replayRoutes(app, st, set)
}
