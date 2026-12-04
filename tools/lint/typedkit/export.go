package typedkit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/importer"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// exportHook lets a test replace export data files with corrupt ones.
var exportHook = func(map[string]string) {}

type listed struct {
	ImportPath string
	Export     string
	Error      *struct{ Err string }
	DepsErrors []*struct{ Err string }
}

// resolveExports asks the go tool once for the export data of every import of the loaded files that is not a module package, so
// dependencies are read as compiled export data (build-cached) instead of being type-checked from source on every run. The go
// command inherits the environment, so GOFLAGS, tags, GOOS and GOARCH apply. Any failure is returned: the lint must not pass
// a tree whose dependencies it could not load.
func (l *loader) resolveExports() error {
	if os.Getenv("LINT_SOURCE_IMPORTER") != "" {
		return nil
	}
	want := l.wanted()
	if len(want) == 0 {
		return nil
	}
	if err := l.list(want); err != nil {
		return err
	}
	for p := range want {
		if l.exp[p] == "" {
			return fmt.Errorf("go list gave no export data for %s, refusing to pass", p)
		}
	}
	exportHook(l.exp)
	l.gc = importer.ForCompiler(l.fset, "gc", func(path string) (io.ReadCloser, error) {
		f := l.exp[path]
		if f == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(filepath.Clean(f))
	})
	return nil
}

// wanted is every import that is not one of the loaded packages.
func (l *loader) wanted() map[string]bool {
	want := map[string]bool{}
	for _, pk := range l.byPath {
		for _, f := range pk.Files {
			for _, im := range f.Imports {
				p, err := strconv.Unquote(im.Path.Value)
				if err != nil || p == "C" || p == "unsafe" || l.byImport[p] != nil || l.pending[p] {
					continue
				}
				want[p] = true
			}
		}
	}
	return want
}

func (l *loader) list(want map[string]bool) error {
	args := []string{"list", "-e", "-export", "-deps", "-json=ImportPath,Export,Error,DepsErrors"}
	for p := range want {
		args = append(args, p)
	}
	var stderr bytes.Buffer
	cmd := exec.Command("go", args...)
	cmd.Dir = l.root
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("go list -export failed, refusing to pass: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p listed
		if err := dec.Decode(&p); err != nil {
			return fmt.Errorf("go list output unreadable, refusing to pass: %v", err)
		}
		if p.Error != nil {
			return fmt.Errorf("go list: %s: %s", p.ImportPath, strings.TrimSpace(p.Error.Err))
		}
		for _, d := range p.DepsErrors {
			return fmt.Errorf("go list: dependency of %s: %s", p.ImportPath, strings.TrimSpace(d.Err))
		}
		if p.Export != "" && l.byImport[p.ImportPath] == nil {
			l.exp[p.ImportPath] = p.Export
		}
	}
	return nil
}
