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
			if strings.Contains(name, "://") || filepath.IsAbs(name) {
				return nil, fmt.Errorf("$ref %s: only files next to the fragment are supported", ref)
			}
			target = filepath.Join(filepath.Dir(file), name)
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
		next, isRef := resp["$ref"].(string)
		if !isRef {
			return resp, nil
		}
		file, doc, ref = target, tdoc, next
	}
	return nil, fmt.Errorf("$ref %s: chain longer than %d (cycle?)", ref, maxRefDepth)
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
