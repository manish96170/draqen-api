package conformance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// seedFile is the F28 mock seed (contract/examples/<module>/seed.json): data for `dq mock`, not an example request. It is reserved and
// ignored here.
const seedFile = "seed.json"

// exampleFile is the file format of contract/examples/<module>/<operationId>.<name>.json (F28):
//
//	{"path": {"id": "..."}, "query": {"first": "5"}, "header": {"X-Foo": "bar"}, "body": {...}, "status": 201}
//
// Every key is optional. The operation id is the part before the first dot of the file name, the label the rest. A value overrides the
// spec example and also satisfies a required input that has no spec example; body replaces the derived body; status is the exact status
// wanted (0: any declared status).
type exampleFile struct {
	Path   map[string]string `json:"path"`
	Query  map[string]string `json:"query"`
	Header map[string]string `json:"header"`
	Body   json.RawMessage   `json:"body"`
	Status int               `json:"status"`
}

type namedFile struct {
	name, label string
	file        exampleFile
}

// value returns the file's value for a parameter of the given location.
func (ef *exampleFile) value(in, name string) (string, bool) {
	if ef == nil {
		return "", false
	}
	m := map[string]map[string]string{"path": ef.Path, "query": ef.Query, "header": ef.Header}[in]
	v, ok := m[name]
	return v, ok
}

// loadFiles reads dir/<module>/*.json by operation id; seed.json is skipped and a file whose operation id is not in the document is an
// error. An empty dir or none adds nothing.
func loadFiles(doc *openapi3.T, dir string) (map[string][]namedFile, error) {
	out := map[string][]namedFile{}
	if dir == "" {
		return out, nil
	}
	known := map[string]bool{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			known[op.OperationID] = true
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	for _, f := range files {
		name := filepath.Base(f)
		if name == seedFile {
			continue
		}
		opID, label, _ := strings.Cut(strings.TrimSuffix(name, ".json"), ".")
		if !known[opID] {
			return nil, fmt.Errorf("conformance: example %s: unknown operation %q", name, opID)
		}
		if label == "" {
			label = "file"
		}
		raw, err := os.ReadFile(f) //nolint:gosec // G304: f comes from a Glob under the examples directory the caller passed
		if err != nil {
			return nil, err
		}
		nf := namedFile{name: name, label: label}
		if err := json.Unmarshal(raw, &nf.file); err != nil {
			return nil, fmt.Errorf("conformance: example %s: %w", name, err)
		}
		out[opID] = append(out[opID], nf)
	}
	return out, nil
}
