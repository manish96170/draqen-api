package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// maxRefDepth bounds a chain of response $refs; a longer chain is treated like a cycle.
const maxRefDepth = 8

// resolveResponse follows a response $ref to the response object it names.
// Supported forms: #/components/responses/Name (this file) and file.yaml#/components/responses/Name
// (a file next to this one). Every other form, a missing file or target, a cycle and an over-long chain are errors.
func (s *docSet) resolveResponse(file string, doc map[string]any, ref string) (map[string]any, error) {
	seen := map[string]bool{}
	for depth := 0; depth < maxRefDepth; depth++ {
		name, ptr, _ := strings.Cut(ref, "#")
		target, tdoc := file, doc
		if name != "" {
			var err error
			if target, err = siblingPath(file, name); err != nil {
				return nil, fmt.Errorf("$ref %s: %v", ref, err)
			}
			d, err := s.load(target)
			if err != nil {
				return nil, fmt.Errorf("$ref %s: %v", ref, err)
			}
			tdoc = d
		}
		key := filepath.Clean(target) + "#" + ptr
		if seen[key] {
			return nil, fmt.Errorf("$ref %s: cycle", ref)
		}
		seen[key] = true
		resp, err := responseAt(tdoc, ptr)
		if err != nil {
			return nil, fmt.Errorf("$ref %s: %v", ref, err)
		}
		raw, has := resp["$ref"]
		if !has {
			return resp, nil
		}
		next, ok := raw.(string)
		if !ok || next == "" {
			return nil, fmt.Errorf("$ref %s: target $ref must be a non-empty string", ref)
		}
		file, doc, ref = target, tdoc, next
	}
	return nil, fmt.Errorf("$ref %s: chain longer than %d (cycle?)", ref, maxRefDepth)
}

// siblingPath returns the path of name when it is a plain file name in the same directory as file,
// and not a symlink leading out of that directory.
func siblingPath(file, name string) (string, error) {
	if name != filepath.Base(name) || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return "", fmt.Errorf("only files next to the fragment are supported")
	}
	dir := filepath.Dir(file)
	target := filepath.Join(dir, name)
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(target); err == nil && filepath.Dir(real) != realDir {
		return "", fmt.Errorf("only files next to the fragment are supported (symlink leaves the directory)")
	}
	return target, nil
}

func responseAt(doc map[string]any, ptr string) (map[string]any, error) {
	name, ok := strings.CutPrefix(ptr, "/components/responses/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("pointer %q is not #/components/responses/<Name>", ptr)
	}
	comps, _ := doc["components"].(map[string]any)
	rs, _ := comps["responses"].(map[string]any)
	r, ok := rs[name].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("response %q not found", name)
	}
	return r, nil
}
