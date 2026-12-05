package conformance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// exampleFile is the file format of contract/examples/<module>/<operationId>.<name>.json (F28):
//
//	{"path": {"id": "..."}, "query": {"first": "5"}, "header": {"X-Foo": "bar"}, "body": {...}, "status": 201}
//
// Every key is optional. The operation id is the part before the first dot of the file name. Path values replace {name} segments of the
// operation path; query, header and body are added to the derived request (the body replaces it); status is the wanted status.
type exampleFile struct {
	Path   map[string]string `json:"path"`
	Query  map[string]string `json:"query"`
	Header map[string]string `json:"header"`
	Body   json.RawMessage   `json:"body"`
	Status int               `json:"status"`
}

// withFiles adds the cases of dir/**.json to base; a file whose operation id is unknown is an error. An empty or missing dir adds nothing.
func withFiles(base []Case, dir string) ([]Case, error) {
	if dir == "" {
		return base, nil
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	byOp := map[string]Case{}
	for _, c := range base {
		byOp[c.OperationID] = c
	}
	out := base
	for _, f := range files {
		name := filepath.Base(f)
		opID, label, _ := strings.Cut(strings.TrimSuffix(name, ".json"), ".")
		b, ok := byOp[opID]
		if !ok {
			return nil, fmt.Errorf("conformance: example %s: unknown operation %q", name, opID)
		}
		raw, err := os.ReadFile(f) //nolint:gosec // G304: f comes from a Glob under the examples directory the caller passed
		if err != nil {
			return nil, err
		}
		var ef exampleFile
		if err := json.Unmarshal(raw, &ef); err != nil {
			return nil, fmt.Errorf("conformance: example %s: %w", name, err)
		}
		out = append(out, ef.apply(b, label))
	}
	return out, nil
}

func (ef exampleFile) apply(b Case, label string) Case {
	c := b
	c.Name = label
	c.WantStatus = ef.Status
	c.Query = url.Values{}
	for k, v := range b.Query {
		c.Query[k] = v
	}
	c.Header = http.Header{}
	for k, v := range b.Header {
		c.Header[k] = v
	}
	c.Params = map[string]string{}
	for k, v := range b.Params {
		c.Params[k] = v
	}
	for k, v := range ef.Path {
		c.Params[k] = v
	}
	for k, v := range ef.Query {
		c.Query.Set(k, v)
	}
	for k, v := range ef.Header {
		c.Header.Set(k, v)
	}
	if len(ef.Body) > 0 {
		c.Body = ef.Body
	}
	return c
}
