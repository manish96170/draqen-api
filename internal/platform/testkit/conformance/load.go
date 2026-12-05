package conformance

import (
	"fmt"
	"path/filepath"

	"github.com/getkin/kin-openapi/openapi3"
)

// Load reads an OpenAPI document with its external `$ref`s (a fragment next to common.yaml loads standalone) and validates it. Failures
// carry the file name and the parser message only.
func Load(path string) (*openapi3.T, error) {
	l := openapi3.NewLoader()
	l.IsExternalRefsAllowed = true
	doc, err := l.LoadFromFile(path)
	if err != nil {
		return nil, fmt.Errorf("conformance: load %s: %w", path, err)
	}
	if err := doc.Validate(l.Context); err != nil {
		return nil, fmt.Errorf("conformance: invalid contract %s: %w", path, err)
	}
	return withProblem(l, doc, path)
}

// withProblem adds the shared `Problem` schema from the common.yaml next to a fragment, so a fragment alone can check its error bodies. A
// merged document already holds it.
func withProblem(l *openapi3.Loader, doc *openapi3.T, path string) (*openapi3.T, error) {
	if doc.Components != nil && doc.Components.Schemas["Problem"] != nil {
		return doc, nil
	}
	common, err := l.LoadFromFile(filepath.Join(filepath.Dir(path), "common.yaml"))
	if err != nil || common.Components == nil || common.Components.Schemas["Problem"] == nil {
		return doc, nil
	}
	if doc.Components == nil {
		doc.Components = &openapi3.Components{}
	}
	if doc.Components.Schemas == nil {
		doc.Components.Schemas = openapi3.Schemas{}
	}
	doc.Components.Schemas["Problem"] = common.Components.Schemas["Problem"]
	return doc, nil
}

// Operations returns the number of operations of the document.
func Operations(doc *openapi3.T) int {
	n := 0
	for _, item := range doc.Paths.Map() {
		n += len(item.Operations())
	}
	return n
}
