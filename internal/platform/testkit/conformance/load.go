package conformance

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Load reads an OpenAPI document with its external `$ref`s (a fragment next to common.yaml loads standalone) and validates it. External
// references resolve to local files under the directory of the document only: a URL (http or any other scheme) or a path outside that
// directory, also through a symlink, is an error (both sides are resolved with EvalSymlinks). Failures carry the file name and the parser message only.
func Load(path string) (*openapi3.T, error) {
	root, err := filepath.Abs(filepath.Dir(path))
	var real string
	if err == nil {
		real, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return nil, fmt.Errorf("conformance: resolve %s: %w", path, err)
	}
	l := openapi3.NewLoader()
	l.IsExternalRefsAllowed = true
	l.ReadFromURIFunc = localFiles(root, real)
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

// localFiles confines reads to root as written (lexically) and, after resolving symlinks, to real, the resolved root.
func localFiles(root, realRoot string) openapi3.ReadFromURIFunc {
	return func(_ *openapi3.Loader, u *url.URL) ([]byte, error) {
		if u.Scheme != "" || u.Host != "" {
			return nil, fmt.Errorf("conformance: reference %q is not a local file", u.String())
		}
		p, err := filepath.Abs(filepath.FromSlash(u.Path))
		if err != nil {
			return nil, err
		}
		if !inside(root, p) {
			return nil, fmt.Errorf("conformance: reference %q leaves the contract directory", u.Path)
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil, err
		}
		if !inside(realRoot, resolved) {
			return nil, fmt.Errorf("conformance: reference %q leaves the contract directory", u.Path)
		}
		return os.ReadFile(resolved) //nolint:gosec // G304: the resolved path is confined to the resolved contract directory above
	}
}

// inside reports whether p is root or below it (both absolute and cleaned).
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
