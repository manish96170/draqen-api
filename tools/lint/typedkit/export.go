package typedkit

import (
	"fmt"
	"go/importer"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// resolveExports asks the go tool once for the export data of every import of the loaded files that is not a module package, so
// dependencies are read as compiled export data (build-cached) instead of being type-checked from source on every run.
func (l *loader) resolveExports() {
	if os.Getenv("LINT_SOURCE_IMPORTER") != "" {
		return
	}
	_, modErr := os.Stat(filepath.Join(l.root, "go.mod"))
	want := map[string]bool{}
	for _, pk := range l.byPath {
		for _, f := range pk.Files {
			for _, im := range f.Imports {
				p, err := strconv.Unquote(im.Path.Value)
				if err != nil || p == "C" || p == "unsafe" || strings.HasPrefix(p, l.mod+"/") {
					continue
				}
				if modErr != nil && strings.Contains(strings.SplitN(p, "/", 2)[0], ".") {
					continue // no module here: a third-party import stays unresolved, exactly as with the source importer
				}
				if _, done := shared.exp[p]; !done {
					want[p] = true
				}
			}
		}
	}
	if len(want) == 0 {
		return
	}
	args := []string{"list", "-e", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}"}
	for p := range want {
		args = append(args, p)
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = l.root
	cmd.Stderr = nil
	out, _ := cmd.Output()
	for _, ln := range strings.Split(string(out), "\n") {
		if ip, ex, ok := strings.Cut(ln, "\t"); ok && ex != "" && !strings.HasPrefix(ip, l.mod+"/") {
			shared.exp[ip] = ex
		}
	}
	for p := range want {
		if _, ok := shared.exp[p]; !ok {
			shared.exp[p] = ""
		}
	}
	if shared.gc == nil {
		shared.gc = importer.ForCompiler(shared.fset, "gc", func(path string) (io.ReadCloser, error) {
			f := shared.exp[path]
			if f == "" {
				return nil, fmt.Errorf("no export data for %s", path)
			}
			return os.Open(f)
		})
	}
}
