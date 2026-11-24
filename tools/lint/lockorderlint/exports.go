package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// listExports asks the go command for the export data of every import that is not a module package. In a module a failure is an error
// (an unresolved pgx import would hide every statement); without go.mod, as in the fixtures, the import stays unresolved.
func (l *loader) listExports() error {
	seen := map[string]bool{}
	for _, pk := range l.byPath {
		for _, f := range pk.Files {
			for _, im := range f.Imports {
				if p, err := strconv.Unquote(im.Path.Value); err == nil && !strings.HasPrefix(p, l.mod+"/") {
					seen[p] = true
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	args := []string{"list", "-e", "-deps", "-export", "-json=ImportPath,Export,Error"}
	for p := range seen {
		args = append(args, p)
	}
	sort.Strings(args[5:])
	cmd := exec.Command("go", args...)
	cmd.Dir = l.root
	var out bytes.Buffer
	cmd.Stdout = &out
	runErr := cmd.Run()
	var first error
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
			l.export[e.ImportPath] = e.Export
		}
		if e.Error != nil && first == nil {
			first = fmt.Errorf("go list: %s: %s", e.ImportPath, e.Error.Err)
		}
	}
	if first == nil && runErr != nil && out.Len() == 0 {
		first = runErr
	}
	return first
}

func (l *loader) lookup(path string) (io.ReadCloser, error) {
	if f, ok := l.export[path]; ok {
		return os.Open(f)
	}
	return nil, fmt.Errorf("no export data for %s", path)
}
