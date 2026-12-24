package bootstrap

import (
	"errors"
	"fmt"
	"maps"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// IdempotencyModule is implemented by a module that owns x-idempotent operations whose response is replayed for an Idempotency-Key
// (router.IdemStoreBody, or router.IdemReference with its Reread). The module returns the mode and callback of each operation id it owns;
// platform code never learns a module's permissions. It runs before the router is built, so app holds only what was wired before
// the router step (DB, Authz, Visibility, Entitlements, Settings, Events, Queue, Usage, Flags, Limiter, Idem, Clock, Obs, Cursors) and
// Router and Config are nil: a callback that needs them must read them from the App when it runs.
type IdempotencyModule interface {
	Module
	IdempotencyRoutes(app *App) map[string]router.IdemRoute
}

// idemOptions is Options.Idempotency plus the routes the modules declare. An operation id declared twice, or not in the route table at all, is
// a boot error; one that belongs to another pin is skipped (that process does not serve it).
func (w *wiring) idemOptions() (router.IdempotencyOptions, error) {
	o := w.o.Idempotency
	o.Routes = maps.Clone(o.Routes)
	if o.Routes == nil {
		o.Routes = map[string]router.IdemRoute{}
	}
	routes := w.o.Routes
	if routes == nil {
		routes = router.Routes
	}
	// A pin is a function split of the route table (x-pin; "" is the api). The module list is shared by every binary (platform.Modules), so a
	// module declares all its operations while a process serves one pin (boot sets no Deps.Pin, so "" today). A declaration for a route of
	// another pin is therefore tolerated and not applied (idempotencyFor rejects a mode for a route that is not served); an id in no pin is an error.
	served, known := map[string]bool{}, map[string]bool{}
	for _, rt := range routes {
		known[rt.OperationID] = true
		served[rt.OperationID] = rt.Pin == ""
	}
	var errs []error
	for _, m := range w.mods {
		im, ok := m.(IdempotencyModule)
		if !ok {
			continue
		}
		name, _ := nameOf(m)
		decl, err := declared(im, w.a)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %q: %w", name, err))
			continue
		}
		for _, id := range sortedIDs(decl) {
			switch _, dup := o.Routes[id]; {
			case !known[id]:
				errs = append(errs, fmt.Errorf("module %q: idempotency route %q is not in the route table", name, id))
			case dup:
				errs = append(errs, fmt.Errorf("module %q: idempotency route %q is declared twice", name, id))
			case served[id]:
				o.Routes[id] = decl[id]
			}
		}
	}
	return o, errors.Join(errs...)
}

func declared(m IdempotencyModule, app *App) (out map[string]router.IdemRoute, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("IdempotencyRoutes panicked: %v", r)
		}
	}()
	return m.IdempotencyRoutes(app), nil
}

func sortedIDs(m map[string]router.IdemRoute) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
