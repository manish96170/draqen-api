package router

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var _ Registry = (*Server)(nil)

// Server is the Registry implementation and the http.Handler that Mount installs.
type Server struct {
	deps  Deps
	all   map[string]*Route
	table *Table
	mu    sync.Mutex
	hs    map[string]Handler
	pipes map[*Route]Handler
	idem  Middleware
}

// NewRegistry validates routes (generated U04 table) and serves only those whose Pin equals deps.Pin.
func NewRegistry(routes []Route, deps Deps) (*Server, error) {
	rs := cloneRoutes(routes)
	s := &Server{deps: deps, all: map[string]*Route{}, hs: map[string]Handler{}}
	var all, owned []*Route
	for i := range rs {
		all, s.all[rs[i].OperationID] = append(all, &rs[i]), &rs[i]
		if rs[i].Pin == deps.Pin {
			owned = append(owned, &rs[i])
		}
	}
	if _, err := newTable(all); err != nil {
		return nil, err
	}
	t, err := newTable(owned)
	if err != nil {
		return s, err
	}
	s.table = t
	if s.idem, err = idempotencyFor(deps, owned); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) Handle(operationID string, h Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.pipes != nil:
		panic("router: Handle after Mount: " + operationID)
	case s.all[operationID] == nil:
		panic("router: unknown operation id " + operationID)
	case h == nil:
		panic("router: nil handler for " + operationID)
	case s.hs[operationID] != nil:
		panic("router: duplicate handler for " + operationID)
	}
	s.hs[operationID] = h
}

// Mount panics, listing every owned route without a handler, then serves all paths through one catch-all entry.
func (s *Server) Mount(mux Mux) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var missing []string
	pipes, mws := map[*Route]Handler{}, withIdempotency(Chain(s.deps), s.idem)
	for id, rt := range s.all {
		if rt.Pin != s.deps.Pin {
			continue
		}
		if h := s.hs[id]; h == nil {
			missing = append(missing, rt.Method+" "+rt.Pattern+" ("+id+")")
		} else {
			pipes[rt] = compose(mws, h)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		panic(fmt.Sprintf("router: %d routes without a handler: %s", len(missing), strings.Join(missing, ", ")))
	}
	s.pipes = pipes
	mux.Handle("/", s)
}

func compose(mws []Middleware, h Handler) Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func (s *Server) ServeHTTP(w http.ResponseWriter, hr *http.Request) {
	meta := newMeta(hr, s.deps.Clock)
	ctx := reqctx.WithMeta(hr.Context(), meta)
	req := &Request{Request: hr.WithContext(ctx), Meta: meta, Query: hr.URL.Query()}
	rt, params, allow, err := s.table.lookup(hr.Method, hr.URL.EscapedPath())
	var h Handler
	if rt != nil && s.pipes[rt] != nil {
		req.Route, req.Params, h = rt.clone(), params, s.pipes[rt]
	} else {
		h = compose(edge(s.deps), s.miss(err, allow))
	}
	resp, herr := h(ctx, req)
	resp = settle(s.deps, req, resp, herr)
	corsDecorate(hr.Context(), s.deps, req, resp)
	writeResponse(w, s.deps, req, resp)
}

func (s *Server) miss(err error, allow []string) Handler {
	return func(_ context.Context, r *Request) (*Response, error) {
		switch {
		case err != nil:
			e := apperr.Validation(apperr.FieldError{Code: "invalid_path", Message: "The path is not valid."})
			return problemResponse(s.deps, r, e), nil
		case len(allow) > 0:
			e := apperr.Validation()
			e.Status, e.MessageKey, e.Message = http.StatusMethodNotAllowed, "error.method_not_allowed", "The method is not allowed for this resource."
			resp := problemResponse(s.deps, r, e)
			resp.header("Allow", strings.Join(allow, ", "))
			return resp, nil
		}
		e := apperr.New(apperr.CodeNotFound, "route.error.not_found")
		e.Message = "The resource was not found."
		return problemResponse(s.deps, r, e), nil
	}
}

// MetaIndex builds the operation-id keyed accessor for a generated Meta table without coupling router to internal/gen: opID extracts the
// operation id of one entry. The slices must be index aligned (same length and operation id at every index), otherwise it errors.
func MetaIndex[M any](routes []Route, meta []M, opID func(M) string) (func(operationID string) (M, bool), error) {
	if len(routes) != len(meta) {
		return nil, fmt.Errorf("router: meta has %d entries for %d routes", len(meta), len(routes))
	}
	idx := make(map[string]M, len(meta))
	for i, m := range meta {
		if opID(m) != routes[i].OperationID {
			return nil, fmt.Errorf("router: meta[%d] is %q, route is %q", i, opID(m), routes[i].OperationID)
		}
		idx[opID(m)] = m
	}
	return func(id string) (M, bool) { m, ok := idx[id]; return m, ok }, nil
}
