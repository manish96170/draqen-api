package main

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

// skipFiles are not module fragments: shared components, the merge base and the allow list. Merged output files are skipped too.
var skipFiles = map[string]bool{"common.yaml": true, "_base.yaml": true, "breaking-allow.yaml": true, "openapi.yaml": true, "openapi.public.yaml": true}

type route struct {
	method string
	segs   []string
	lits   int
	op     *openapi3.Operation
}

// Server answers every operation of the contract fragments with the example the contract declares. It holds no state and never
// invents data: an operation (or status) without an example answers 501 with a Problem body.
type Server struct{ routes []route }

// New loads every fragment of dir (contract/*.yaml).
func New(dir string) (*Server, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	s := &Server{}
	for _, f := range files {
		if skipFiles[filepath.Base(f)] {
			continue
		}
		doc, err := conformance.Load(f)
		if err != nil {
			return nil, err
		}
		s.add(doc)
	}
	if len(s.routes) == 0 {
		return nil, fmt.Errorf("mockserver: no operations under %s", dir)
	}
	return s, nil
}

func (s *Server) add(doc *openapi3.T) {
	prefix := ""
	if len(doc.Servers) > 0 {
		raw := doc.Servers[0].URL
		if u, err := url.Parse(raw); err == nil {
			raw = u.EscapedPath()
		}
		prefix = strings.TrimRight(raw, "/")
	}
	for path, item := range doc.Paths.Map() {
		segs := strings.Split(strings.Trim(prefix+path, "/"), "/")
		lits := 0
		for _, g := range segs {
			if !strings.HasPrefix(g, "{") {
				lits++
			}
		}
		for method, op := range item.Operations() {
			s.routes = append(s.routes, route{method: method, segs: segs, lits: lits, op: op})
		}
	}
}

func (s *Server) match(method, path string) (best *route, pathSeen bool) {
	got := strings.Split(strings.Trim(path, "/"), "/")
	for i := range s.routes {
		r := &s.routes[i]
		if !segsMatch(r.segs, got) {
			continue
		}
		pathSeen = true
		if r.method == method && (best == nil || r.lits > best.lits) {
			best = r
		}
	}
	return best, pathSeen
}

func segsMatch(tpl, got []string) bool {
	if len(tpl) != len(got) {
		return false
	}
	for i, g := range tpl {
		if got[i] == "" || (!strings.HasPrefix(g, "{") && g != got[i]) {
			return false
		}
	}
	return true
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Request-Id", "mock")
	rt, seen := s.match(r.Method, r.URL.EscapedPath())
	switch {
	case rt == nil && seen:
		problem(w, http.StatusMethodNotAllowed, "method not allowed")
	case rt == nil:
		problem(w, http.StatusNotFound, "no such route")
	default:
		serve(w, r, rt.op)
	}
}
