package router

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// IdempotencyConfig is the idempotency wiring of a Registry. A Registry that serves any Idempotent POST, PATCH or PUT route refuses to be
// built without it (NewRegistry error) and puts IdempotencyMW into every pipeline itself, after Deps.Middleware and before the handler, so
// omitting the middleware is impossible and guardMW denies a keyed mutation that reaches a handler without the middleware's proof.
// ClaimOnly says which operations are x-idempotent: claim-only (never stores a response); RequireKey, when set, lists the operations
// whose key must be honored (create, reveal-once, batch) and is checked against Route.Idempotent.
type IdempotencyConfig struct {
	Store   idempotency.Store
	Options IdempotencyOptions
}

func claims(rt *Route) bool {
	return rt.Idempotent && (rt.Method == http.MethodPost || rt.Method == http.MethodPatch || rt.Method == http.MethodPut)
}

// idempotencyFor validates cfg against the routes this process serves and builds the middleware, or returns the full list of problems.
func idempotencyFor(d Deps, owned []*Route) (Middleware, error) {
	cfg, o := d.Idempotency, IdempotencyOptions{}
	if cfg != nil {
		o = cfg.Options
	}
	var bad []string
	idem := map[string]bool{}
	for _, rt := range owned {
		if rt.Idempotent {
			idem[rt.OperationID] = true
			if !claims(rt) {
				bad = append(bad, rt.OperationID+": Idempotent route is "+rt.Method+", IdempotencyMW never claims it")
			}
		}
		if cfg != nil && o.RequireKey != nil && o.RequireKey(rt.OperationID) && !rt.Idempotent {
			bad = append(bad, rt.OperationID+": a key is required but the route is not Idempotent")
		}
		if cfg != nil && rt.Idempotent && o.RevealOnce != nil && o.ClaimOnly != nil {
			if _, ok := o.Routes[rt.OperationID]; !ok && !o.RevealOnce(rt.OperationID) && !o.ClaimOnly(rt.OperationID) {
				bad = append(bad, rt.OperationID+": Idempotent operation has no mode")
			}
		}
	}
	switch {
	case cfg == nil && len(idem) == 0:
		return nil, nil
	case cfg == nil:
		bad = append(bad, "Deps.Idempotency is required: the registry serves Idempotent routes")
	case o.ClaimOnly == nil:
		bad = append(bad, "Deps.Idempotency.Options.ClaimOnly is required")
	}
	if cfg != nil {
		for id := range o.Routes {
			if !idem[id] {
				bad = append(bad, id+": mode listed for an operation that is not an Idempotent route of this pin")
			}
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return nil, errors.New("router: idempotency boot check failed: " + strings.Join(bad, "; "))
	}
	return IdempotencyMW(d, cfg.Store, o)
}

// withIdempotency inserts mw after the caller's middleware and before guardMW (the last two of Chain).
func withIdempotency(chain []Middleware, mw Middleware) []Middleware {
	if mw == nil {
		return chain
	}
	n := len(chain) - 2
	out := append([]Middleware(nil), chain[:n]...)
	return append(append(out, mw), chain[n:]...)
}
