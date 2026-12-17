package cycles_test

import "github.com/manish96170/draqen-api/internal/platform/router"

// designedRoutes are the routes of the operation that stays in the designed fragment (contract/planning-cycles-releases.yaml) until their dependency
// lands: listCycles waits for the stable cursor key. It is mounted here so the
// handlers are tested before the contract mounts them.
func designedRoutes() []router.Route {
	mk := func(method, pattern, op, perm string) router.Route {
		return router.Route{Method: method, Pattern: pattern, OperationID: op, Module: "cycles", Auth: "bearer", Permissions: []string{perm},
			Cost: router.CostSpec{Base: 1}, BodyLimit: 1 << 20, TimeoutMS: 25000}
	}
	return []router.Route{
		mk("GET", "/v1/cycles", "listCycles", "cycle.read"),
	}
}
