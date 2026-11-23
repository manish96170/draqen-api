package router

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// AuthMode is "bearer" (default), "public", "signed" (HMAC/Bearer secret edge endpoints), "instance" (instance realm only).
type AuthMode string

// CostSpec is the 12-api-conventions section 8 cost model.
type CostSpec struct {
	Base      float64
	PerItem   float64
	ItemParam string
	Includes  map[string]int
}

// Route is one generated row (internal/gen/routes_gen.go, never edited).
type Route struct {
	Method, Pattern string // "GET", "/v1/issues/{id}"
	OperationID     string
	Module          string   // x-module
	Auth            AuthMode // x-auth
	Permissions     []string // x-permissions
	Entitlement     string   // x-entitlement ("" none)
	Cost            CostSpec // x-cost
	Idempotent      bool     // x-idempotent
	BodyLimit       int64    // x-body-limit bytes, default 1 MiB
	TimeoutMS       int      // x-timeout-ms, default 25000
	Pin             string   // x-pin: pin to its own function ("" = api)
	RequestSchema   string
	ResponseSchemas string
}

// Routes is filled by the generated file (U04); empty until then.
var Routes []Route

// Pagination is forward only at launch (12-api-conventions section 4): first default 50, max 250, with after. Request.Page rejects last and
// before with validation_failed; a list that needs backward paging adds its own fragment and parser.
type Pagination struct {
	First   *int
	After   string
	OrderBy string
	Count   bool
}

type Request struct {
	*http.Request
	Route  *Route
	Params map[string]string // path params, already unescaped
	Query  url.Values
	Actor  reqctx.Actor
	Meta   *reqctx.Meta
}

type Response struct {
	Status      int
	Body        any
	Headers     http.Header
	Raw         []byte
	ContentType string
	Stream      func(io.Writer) error
}

type Handler func(ctx context.Context, r *Request) (*Response, error)

type Middleware func(Handler) Handler

// Mux is the net/http multiplexer the Registry mounts onto (placeholder shape, additive changes allowed).
type Mux interface {
	Handle(pattern string, h http.Handler)
}

// Deps wires the middleware chain (fields are added by U08, U09, U17, U19; additive only; construct with keyed fields).
// Problem is the policy the problem writer (mw 14) renders with, built from instance config.
type Deps struct{ Problem apperr.Policy }

// Registry: Handle with a duplicate or unknown operation id panics at boot; Mount fails listing routes without exactly one Handler.
type Registry interface {
	Handle(operationID string, h Handler)
	Mount(mux Mux)
}
