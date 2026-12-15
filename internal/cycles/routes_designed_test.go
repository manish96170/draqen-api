package cycles_test

import "github.com/manish96170/draqen-api/internal/platform/router"

// designedRoutes are the routes of the operations that stay in the designed fragment (contract/planning-cycles-releases.yaml) until their dependency
// lands: createCycle and updateCycle need the cycles.* and regional.timezone registry rows, listCycles the stable cursor key. They are mounted here so the
// handlers are tested before the contract mounts them.
func designedRoutes() []router.Route {
	mk := func(method, pattern, op, perm string) router.Route {
		return router.Route{Method: method, Pattern: pattern, OperationID: op, Module: "cycles", Auth: "bearer", Permissions: []string{perm},
			Cost: router.CostSpec{Base: 1}, BodyLimit: 1 << 20, TimeoutMS: 25000}
	}
	return []router.Route{
		mk("GET", "/v1/cycles", "listCycles", "cycle.read"),
		mk("POST", "/v1/cycles", "createCycle", "cycle.manage"),
		mk("PATCH", "/v1/cycles/{id}", "updateCycle", "cycle.manage"),
	}
}
