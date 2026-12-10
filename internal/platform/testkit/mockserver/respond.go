package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func problem(w http.ResponseWriter, status int, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": title, "status": status})
}

// serve answers with the example of the status asked for by `Prefer: code=NNN`, else of the lowest declared 2xx.
func serve(w http.ResponseWriter, r *http.Request, op *openapi3.Operation) {
	code := wantedStatus(r.Header.Get("Prefer"), op)
	if code == 0 {
		problem(w, http.StatusNotImplemented, "operation "+op.OperationID+" declares no 2xx status")
		return
	}
	resp := op.Responses.Status(code)
	if resp == nil || resp.Value == nil {
		problem(w, http.StatusNotImplemented, "status "+strconv.Itoa(code)+" is not declared by "+op.OperationID)
		return
	}
	if len(resp.Value.Content) == 0 {
		w.WriteHeader(code)
		return
	}
	ct, body, ok := example(resp.Value.Content)
	if !ok {
		problem(w, http.StatusNotImplemented, "no example for "+op.OperationID+" "+strconv.Itoa(code))
		return
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func wantedStatus(prefer string, op *openapi3.Operation) int {
	for _, p := range strings.Split(prefer, ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(p), "code="); ok {
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
	}
	best := 0
	for k := range op.Responses.Map() {
		if n, err := strconv.Atoi(k); err == nil && n >= 200 && n < 300 && (best == 0 || n < best) {
			best = n
		}
	}
	return best
}

// example picks, per content type (sorted), the explicit example, then the first named example (sorted), then the schema example.
func example(content openapi3.Content) (string, any, bool) {
	types := make([]string, 0, len(content))
	for t := range content {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		mt := content[t]
		if mt == nil || !strings.Contains(t, "json") {
			continue
		}
		if mt.Example != nil {
			return t, mt.Example, true
		}
		names := make([]string, 0, len(mt.Examples))
		for n := range mt.Examples {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if e := mt.Examples[n]; e != nil && e.Value != nil && e.Value.Value != nil {
				return t, e.Value.Value, true
			}
		}
		if mt.Schema != nil && mt.Schema.Value != nil && mt.Schema.Value.Example != nil {
			return t, mt.Schema.Value.Example, true
		}
	}
	return "", nil, false
}
