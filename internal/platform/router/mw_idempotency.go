package router

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// IdemMode says what a route may keep of its response. The zero value is IdemWithhold: an operation the boot code did not list stores
// nothing and replays as replay_unavailable, so forgetting a reveal-once route can never write a secret.
type IdemMode int

const (
	IdemWithhold  IdemMode = iota // claim only: status recorded, body never stored (x-reveal-once, claim-only, unlisted)
	IdemStoreBody                 // non-issue resource: body <= 64 KB stored; Authorize runs again before a replay is served
	IdemReference                 // issue family: ids only; Reread answers the replay under the caller's predicate (R2-X3)
)

// IdemRoute configures one operation id.
type IdemRoute struct {
	Mode      IdemMode
	Reread    func(ctx context.Context, r *Request, st idempotency.Stored) (*Response, error) // IdemReference: current read path
	Authorize func(ctx context.Context, r *Request) error                                     // IdemStoreBody: permission check of the route
}

// IdempotencyOptions: Routes is keyed by operation id. RevealOnce is required and wins over Routes (a reveal-once operation is always
// withheld, even when listed as IdemStoreBody by mistake).
type IdempotencyOptions struct {
	Routes     map[string]IdemRoute
	RevealOnce func(operationID string) bool
	ClaimOnly  func(operationID string) bool // x-idempotent: claim-only; optional here, required by Deps.Idempotency; always withheld
	RequireKey func(operationID string) bool // operations whose key must be honored (create, reveal-once, batch); optional
}

const (
	idemHeader   = "Idempotency-Key"
	replayHeader = "Idempotent-Replay"
	storeTimeout = 5 * time.Second
)

// IdempotencyMW (10) claims the Idempotency-Key of POST, PATCH and PUT routes with x-idempotent, answers a replay, and records or releases
// the result. It fails closed: a store error, a bad key, a missing proof of auth and tenancy, or an unsupported credential refuses the
// request before the handler runs. A request without a key runs unclaimed. A nil or typed-nil store, a missing RevealOnce, or a route mode
// without its callback is a boot error.
func IdempotencyMW(d Deps, st idempotency.Store, o IdempotencyOptions) (Middleware, error) {
	if isNil(st) || o.RevealOnce == nil {
		return nil, errors.New("router: IdempotencyMW needs a Store and a RevealOnce predicate")
	}
	for id, rt := range o.Routes {
		if (rt.Mode == IdemReference && rt.Reread == nil) || (rt.Mode == IdemStoreBody && rt.Authorize == nil) || rt.Mode < 0 || rt.Mode > IdemReference {
			return nil, errors.New("router: IdempotencyMW route " + id + " lacks the callback of its mode")
		}
		if o.ClaimOnly != nil && o.ClaimOnly(id) && rt.Mode != IdemWithhold {
			return nil, errors.New("router: IdempotencyMW route " + id + " is claim-only and must be IdemWithhold")
		}
	}
	o.Routes = maps.Clone(o.Routes)
	m := &idem{d: d, st: st, o: o}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if ctx.Value(idemProofKey{}) == true {
				return next(ctx, r)
			}
			ctx = context.WithValue(ctx, idemProofKey{}, true)
			resp, err := m.serve(ctx, r, next)
			return settle(d, r, resp, err), nil
		}
	}, nil
}

type idem struct {
	d  Deps
	st idempotency.Store
	o  IdempotencyOptions
}

func (m *idem) mode(op string) IdemRoute {
	rt := m.o.Routes[op]
	if m.o.RevealOnce(op) || (m.o.ClaimOnly != nil && m.o.ClaimOnly(op)) {
		return IdemRoute{Mode: IdemWithhold}
	}
	return rt
}

func eligible(r *Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPatch, http.MethodPut:
		return r.Route.Idempotent
	}
	return false
}

func (m *idem) serve(ctx context.Context, r *Request, next Handler) (*Response, error) {
	if r.Route == nil {
		return nil, apperr.New(apperr.CodeInternal, "")
	}
	vals := r.Header.Values(idemHeader)
	if !eligible(r) || len(vals) == 0 {
		return next(ctx, r)
	}
	if len(vals) > 1 || !validHeaderKey(vals[0]) {
		return nil, invalid(idemHeader, "invalid_idempotency_key", "Idempotency-Key must be 1 to 255 printable characters.")
	}
	k, err := m.key(ctx, r, vals[0])
	if err != nil {
		return nil, err
	}
	body, err := r.body()
	if err != nil {
		return nil, err
	}
	h, err := m.st.Begin(ctx, k, idempotency.RequestHash(r.Method, r.Route.Pattern, r.Params, body))
	if err != nil {
		return nil, beginErr(err)
	}
	rt := m.mode(r.Route.OperationID)
	if h.Replay != nil {
		return m.replay(ctx, r, rt, *h.Replay)
	}
	return m.own(ctx, r, rt, &IdempotencyClaim{h: h}, next)
}

func validHeaderKey(v string) bool {
	if v == "" || len(v) > 4*maxIdemKey || !utf8.ValidString(v) {
		return false
	}
	n := 0
	for _, c := range v {
		if c < 0x20 || c == 0x7f || c == utf8.RuneError {
			return false
		}
		n++
	}
	return n <= maxIdemKey
}

const maxIdemKey = 255

func beginErr(err error) error {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		switch ae.Code {
		case apperr.CodeIdempotencyKeyReuse, apperr.CodeReplayUnavailable:
			return ae
		case apperr.CodeRequestInProgress:
			c := *ae
			c.Retry = time.Second
			return &c
		}
	}
	return apperr.New(apperr.CodeServiceUnavailable, "")
}
