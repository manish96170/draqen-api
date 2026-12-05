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

// Case is the example request of one operation. Status, when set, is the exact status wanted (an example file's `status`); otherwise
// Success asks for any declared 2xx, and with neither any declared status passes.
type Case struct {
	OperationID string
	Name        string
	Method      string
	Template    string
	Params      map[string]string
	Query       url.Values
	Header      http.Header
	Body        []byte
	Status      int
	Success     bool
}

// Request builds the http.Request (path relative to the host; the server prefix of the document is part of Template). Path values are
// escaped once: Path holds the decoded form and RawPath the encoded one.
func (c Case) Request() (*http.Request, error) {
	raw, plain := c.Template, c.Template
	for k, v := range c.Params {
		raw = strings.ReplaceAll(raw, "{"+k+"}", url.PathEscape(v))
		plain = strings.ReplaceAll(plain, "{"+k+"}", v)
	}
	u := url.URL{Path: plain, RawPath: raw, RawQuery: c.Query.Encode()}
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

// Cases derives the example request of every operation of the document, sorted by path then method, plus one case per example file of dir
// (see file.go). A file supplies values before derivation fails: an operation whose derived case lacks an example for a required input is
// served by its files alone; without files it is an error naming the operation, because a route without an example cannot be tested.
func Cases(doc *openapi3.T, dir string) ([]Case, error) {
	prefix := ""
	if len(doc.Servers) > 0 {
		prefix = strings.TrimRight(doc.Servers[0].URL, "/")
	}
	files, err := loadFiles(doc, dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for p := range doc.Paths.Map() {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []Case
	for _, p := range paths {
		item := doc.Paths.Value(p)
		ops := item.Operations()
		methods := make([]string, 0, len(ops))
		for m := range ops {
			methods = append(methods, m)
		}
		sort.Strings(methods)
		for _, m := range methods {
			op := ops[m]
			c, err := derive(prefix, p, m, item, op, nil)
			switch {
			case err == nil:
				out = append(out, c)
			case len(files[op.OperationID]) == 0:
				return nil, err
			}
			for _, f := range files[op.OperationID] {
				fc, err := derive(prefix, p, m, item, op, &f.file)
				if err != nil {
					return nil, fmt.Errorf("%s (example %s): %w", op.OperationID, f.name, err)
				}
				fc.Name, fc.Status, fc.Success = f.label, f.file.Status, false
				out = append(out, fc)
			}
		}
	}
	return out, nil
}

func derive(prefix, path, method string, item *openapi3.PathItem, op *openapi3.Operation, ef *exampleFile) (Case, error) {
	c := Case{OperationID: op.OperationID, Name: "spec", Method: method, Template: prefix + path, Params: map[string]string{},
		Query: url.Values{}, Header: http.Header{}, Success: has2xx(op)}
	params := append(openapi3.Parameters{}, item.Parameters...)
	params = append(params, op.Parameters...)
	for _, pr := range params {
		p := pr.Value
		s, ok := ef.value(p.In, p.Name)
		if !ok {
			var v any
			if v, ok = exampleOf(p.Example, p.Examples, p.Schema); ok {
				s = fmt.Sprint(v)
			}
		}
		if !ok {
			if p.Required {
				return c, fmt.Errorf("conformance: %s %s: required %s parameter %q has no example", method, path, p.In, p.Name)
			}
			continue
		}
		switch p.In {
		case "path":
			c.Params[p.Name] = s
		case "query":
			c.Query.Set(p.Name, s)
		case "header":
			c.Header.Set(p.Name, s)
		}
	}
	return c, deriveBody(&c, op, ef, method, path)
}

func deriveBody(c *Case, op *openapi3.Operation, ef *exampleFile, method, path string) error {
	if ef != nil && len(ef.Body) > 0 {
		c.Body = ef.Body
		return nil
	}
	if op.RequestBody == nil || op.RequestBody.Value == nil {
		return nil
	}
	mt := op.RequestBody.Value.Content.Get("application/json")
	if mt == nil {
		return nil
	}
	v, ok := exampleOf(mt.Example, mt.Examples, mt.Schema)
	switch {
	case ok:
		b, err := json.Marshal(v)
		c.Body = b
		return err
	case op.RequestBody.Value.Required:
		return fmt.Errorf("conformance: %s %s: request body has no example", method, path)
	}
	return nil
}
