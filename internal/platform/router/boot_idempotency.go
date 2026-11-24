package router

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// IdempotencyWiring is IdempotencyMW plus proof that Mount put it into the pipeline of every served route. Put Middleware() into
// Deps.Middleware, Mount, then call CheckIdempotencyBoot before the server accepts traffic.
type IdempotencyWiring struct {
	mw      Middleware
	applied atomic.Int64
}

// NewIdempotencyWiring builds IdempotencyMW (same errors) and wraps it so Mount is observed.
func NewIdempotencyWiring(d Deps, st idempotency.Store, o IdempotencyOptions) (*IdempotencyWiring, error) {
	inner, err := IdempotencyMW(d, st, o)
	if err != nil {
		return nil, err
	}
	w := &IdempotencyWiring{}
	w.mw = func(next Handler) Handler {
		w.applied.Add(1)
		return inner(next)
	}
	return w, nil
}

// Middleware is the value to place in Deps.Middleware.
func (w *IdempotencyWiring) Middleware() Middleware { return w.mw }

// CheckIdempotencyBoot fails closed (one error listing every problem) unless, for the routes served by pin, (1) the middleware was
// composed into every served pipeline, (2) every Idempotent route is POST, PATCH or PUT (any other method is never claimed), (3) every
// Idempotent operation has a mode: a Routes entry, reveal-once or claim-only, and (4) Routes names no operation that is not an
// Idempotent route of this pin. Call it after Mount.
func CheckIdempotencyBoot(routes []Route, pin string, o IdempotencyOptions, claimOnly func(operationID string) bool, w *IdempotencyWiring) error {
	var bad []string
	if w == nil || o.RevealOnce == nil || claimOnly == nil {
		return errors.New("router: idempotency boot check needs the wiring, RevealOnce and claimOnly")
	}
	owned, idem := 0, map[string]bool{}
	for _, rt := range routes {
		if rt.Pin != pin {
			continue
		}
		owned++
		if !rt.Idempotent {
			continue
		}
		idem[rt.OperationID] = true
		if m := rt.Method; m != http.MethodPost && m != http.MethodPatch && m != http.MethodPut {
			bad = append(bad, rt.OperationID+": Idempotent route is "+m+", IdempotencyMW never claims it")
		}
		if _, ok := o.Routes[rt.OperationID]; !ok && !o.RevealOnce(rt.OperationID) && !claimOnly(rt.OperationID) {
			bad = append(bad, rt.OperationID+": Idempotent operation has no mode")
		}
	}
	for id := range o.Routes {
		if !idem[id] {
			bad = append(bad, id+": mode listed for an operation that is not an Idempotent route of this pin")
		}
	}
	if n := w.applied.Load(); owned > 0 && n != int64(owned) {
		bad = append(bad, "IdempotencyMW is in the pipeline of "+strconv.FormatInt(n, 10)+" of "+strconv.Itoa(owned)+" routes (not in Deps.Middleware, or Mount not run)")
	}
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	return errors.New("router: idempotency boot check failed: " + strings.Join(bad, "; "))
}
