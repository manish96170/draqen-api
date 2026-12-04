package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/manish96170/draqen-api/tools/lint/typedkit"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// exports asks the go command for the export data of every import of the selected files that is not a module package. In a module a
// failure is an error (an unresolved pgx import would hide every statement); without go.mod, as in the fixtures, the import stays
// unresolved and the type error that follows is reported as unanalysed.
func (src *source) exports(pkgs map[string]*typedkit.Pkg, goos string) (map[string]string, error) {
	seen := map[string]bool{}
	for _, pk := range pkgs {
		for _, f := range pk.Files {
			for _, im := range f.Imports {
				if p, err := strconv.Unquote(im.Path.Value); err == nil && !strings.HasPrefix(p, src.mod+"/") {
					seen[p] = true
				}
			}
		}
	}
	if len(seen) == 0 {
		return map[string]string{}, nil
	}
	var paths []string
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	key := goos + "|" + strings.Join(paths, ",")
	if got, ok := src.cache[key]; ok {
		return got, nil
	}
	cmd := exec.Command("go", append([]string{"list", "-e", "-deps", "-export", "-json=ImportPath,Export,Error"}, paths...)...) //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	cmd.Dir, cmd.Env = src.root, append(os.Environ(), "GOOS="+goos)
	var out bytes.Buffer
	cmd.Stdout = &out
	runErr := cmd.Run()
	exp, first := map[string]string{}, error(nil)
	for dec := json.NewDecoder(&out); ; {
		var e struct {
			ImportPath, Export string
			Error              *struct{ Err string }
		}
		if err := dec.Decode(&e); err != nil {
			if err != io.EOF && first == nil {
				first = err
			}
			break
		}
		if e.Export != "" {
			exp[e.ImportPath] = e.Export
		}
		if e.Error != nil && first == nil {
			first = fmt.Errorf("go list: %s: %s", e.ImportPath, e.Error.Err)
		}
	}
	if first == nil && runErr != nil {
		first = runErr
	}
	src.cache[key] = exp
	return exp, first
}

func (l *loader) lookup(path string) (io.ReadCloser, error) {
	if f, ok := l.export[path]; ok {
		return os.Open(filepath.Clean(f))
	}
	return nil, fmt.Errorf("no export data for %s", path)
}
