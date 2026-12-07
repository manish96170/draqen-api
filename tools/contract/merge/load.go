package merge

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Files that sit next to the fragments but are not fragments. openapi.yaml and openapi.public.yaml are the merge outputs, so a run
// with the output directory equal to the input directory never reads its own result.
var notFragments = map[string]bool{"breaking-allow.yaml": true, "openapi.yaml": true, "openapi.public.yaml": true}

// Shared fragments define the components every module may reference; a module cannot redefine them (RULE-3).
var shared = map[string]bool{"_base.yaml": true, "common.yaml": true}

// Fragment is one parsed contract file.
type Fragment struct {
	File string // base name, for example issues.yaml
	Doc  map[string]any
}

// Module is the file name without extension.
func (f Fragment) Module() string { return strings.TrimSuffix(f.File, ".yaml") }

// Shared reports whether the fragment is _base.yaml or common.yaml.
func (f Fragment) Shared() bool { return shared[f.File] }

// Load reads dir/*.yaml in merge order: _base.yaml, common.yaml, then the modules by file name.
func Load(dir string) ([]Fragment, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, n := range names {
		if b := filepath.Base(n); !notFragments[b] {
			files = append(files, b)
		}
	}
	sort.Slice(files, func(i, j int) bool { return rank(files[i]) < rank(files[j]) })
	if len(files) == 0 || files[0] != "_base.yaml" {
		return nil, Problems{{CodeBaseMissing, "_base.yaml not found in " + filepath.Base(dir)}}
	}
	out := make([]Fragment, 0, len(files))
	var total int64
	for _, f := range files {
		raw, err := readFragment(dir, f, &total)
		if err != nil {
			return nil, err
		}
		doc, err := Parse(raw)
		if err != nil {
			code := CodeParse
			if errors.Is(err, errComplex) {
				code = CodeYAMLTooComplex
			} else if errors.Is(err, errMergeKey) {
				code = CodeYAMLMergeKey
			} else if errors.Is(err, errInternalAlias) {
				code = CodeInternalNotBool
			} else if errors.Is(err, errKeyPlain) {
				code = CodeYAMLKeyNotPlain
			}
			return nil, Problems{{code, f + ": " + err.Error()}}
		}
		out = append(out, Fragment{File: f, Doc: doc})
	}
	return out, nil
}

func rank(f string) string {
	switch f {
	case "_base.yaml":
		return "0"
	case "common.yaml":
		return "1"
	}
	return "2" + f
}

// Input limits: one file, all files together, and the YAML nodes a document may expand to through aliases (RULE-1 input hygiene).
var (
	maxFileBytes  int64 = 8 << 20
	maxTotalBytes int64 = 64 << 20
)

// readFragment reads one regular file inside dir. A symlink is followed only when its target is a regular file below dir.
func readFragment(dir, name string, total *int64) ([]byte, error) {
	path := filepath.Join(dir, name)
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, Problems{{CodeInputRejected, name + ": symlink resolves outside the input directory"}}
	}
	li, err := os.Lstat(real)
	if err != nil {
		return nil, err
	}
	if !li.Mode().IsRegular() {
		return nil, Problems{{CodeInputRejected, name + ": not a regular file"}}
	}
	f, err := os.OpenFile(real, openFlags, 0) //nolint:gosec // G304: real is inside the -dir flag directory of a developer tool, checked above
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(li, st) {
		return nil, Problems{{CodeInputRejected, name + ": not a regular file, or it changed while it was opened"}}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxFileBytes {
		return nil, Problems{{CodeInputTooLarge, fmt.Sprintf("%s: more than %d bytes", name, maxFileBytes)}}
	}
	if *total += int64(len(raw)); *total > maxTotalBytes {
		return nil, Problems{{CodeInputTooLarge, fmt.Sprintf("%s: the fragments together exceed %d bytes", name, maxTotalBytes)}}
	}
	return raw, nil
}
