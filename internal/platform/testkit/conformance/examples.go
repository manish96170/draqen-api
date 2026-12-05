package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Case is the example request of one operation. WantStatus 0 means any status the operation declares; the spec derived case wants the lowest
// declared 2xx.
type Case struct {
	OperationID string
	Name        string
	Method      string
	Template    string
	Params      map[string]string
	Query       url.Values
	Header      http.Header
	Body        []byte
	WantStatus  int
}

// Request builds the http.Request (path relative to the host; the server prefix of the document is part of Path).
func (c Case) Request() (*http.Request, error) {
	p := c.Template
	for k, v := range c.Params {
		p = strings.ReplaceAll(p, "{"+k+"}", url.PathEscape(v))
	}
	u := url.URL{Path: p, RawQuery: c.Query.Encode()}
	req, err := http.NewRequest(c.Method, u.String(), bytes.NewReader(c.Body))
	if err != nil {
		return nil, err
	}
	for k, v := range c.Header {
		req.Header[k] = v
	}
	if len(c.Body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// Cases derives the example request of every operation of the document, sorted by path then method. A required parameter or body without an
// example is an error naming the operation: a route without an example cannot be conformance tested. Files from dir (see file.go) replace
// the derived case of their operation and add named cases.
func Cases(doc *openapi3.T, dir string) ([]Case, error) {
	prefix := ""
	if len(doc.Servers) > 0 {
		prefix = strings.TrimRight(doc.Servers[0].URL, "/")
	}
	var out []Case
	var paths []string
	for p := range doc.Paths.Map() {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		item := doc.Paths.Value(p)
		ops := item.Operations()
		methods := make([]string, 0, len(ops))
		for m := range ops {
			methods = append(methods, m)
		}
		sort.Strings(methods)
		for _, m := range methods {
			c, err := derive(prefix, p, m, item, ops[m])
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
	}
	return withFiles(out, dir)
}

func derive(prefix, path, method string, item *openapi3.PathItem, op *openapi3.Operation) (Case, error) {
	c := Case{OperationID: op.OperationID, Name: "spec", Method: method, Template: prefix + path, Params: map[string]string{},
		Query: url.Values{}, Header: http.Header{}, WantStatus: lowest2xx(op)}
	params := append(openapi3.Parameters{}, item.Parameters...)
	params = append(params, op.Parameters...)
	for _, pr := range params {
		p := pr.Value
		v, ok := exampleOf(p.Example, p.Examples, p.Schema)
		if !ok {
			if p.Required {
				return c, fmt.Errorf("conformance: %s %s: required %s parameter %q has no example", method, path, p.In, p.Name)
			}
			continue
		}
		s := fmt.Sprint(v)
		switch p.In {
		case "path":
			c.Params[p.Name] = s
		case "query":
			c.Query.Set(p.Name, s)
		case "header":
			c.Header.Set(p.Name, s)
		}
	}
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		if mt := op.RequestBody.Value.Content.Get("application/json"); mt != nil {
			v, ok := exampleOf(mt.Example, mt.Examples, mt.Schema)
			switch {
			case ok:
				c.Body, _ = json.Marshal(v)
			case op.RequestBody.Value.Required:
				return c, fmt.Errorf("conformance: %s %s: request body has no example", method, path)
			}
		}
	}
	return c, nil
}
