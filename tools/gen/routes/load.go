package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// generatedArtifacts are the merged contracts F28 writes next to the fragments; reading them would duplicate every operation.
var generatedArtifacts = map[string]bool{"openapi.yaml": true, "openapi.public.yaml": true}

// designedStability marks a fragment whose operations are in the contract but not built: they are validated, not emitted.
const designedStability = "designed"

var paramRe = regexp.MustCompile(`\{[^}]*\}`)

func prefixOf(doc map[string]any, def string) string {
	servers, _ := doc["servers"].([]any)
	if len(servers) > 0 {
		s, _ := servers[0].(map[string]any)
		if u, _ := s["url"].(string); strings.HasPrefix(u, "/") {
			return strings.TrimRight(u, "/")
		}
	}
	return def
}

// parseDoc parses the operations of one contract file.
func parseDoc(file string, data []byte, defPrefix string, p *Problems) []Entry {
	return parseDocWith(newDocSet(), file, data, defPrefix, p)
}

func parseDocWith(ds *docSet, file string, data []byte, defPrefix string, p *Problems) []Entry {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		p.errf(file, "invalid YAML: %v", err)
		return nil
	}
	if normaliseDoc(file, doc, p) {
		return nil
	}
	prefix := prefixOf(doc, defPrefix)
	paths, _ := doc["paths"].(map[string]any)
	var out []Entry
	for path, item := range paths {
		ops, _ := item.(map[string]any)
		for _, method := range methods {
			raw, ok := ops[method].(map[string]any)
			if !ok {
				continue
			}
			n := len(p.Errors)
			e, ok := parseOp(file, strings.ToUpper(method), path, prefix+path, raw, doc, ds, p)
			if ds.strict {
				checkCostSpec(opLoc(file, strings.ToUpper(method), path), raw, ops, doc, file, ds, p)
			}
			if ok && len(p.Errors) == n {
				out = append(out, e)
			}
		}
	}
	if doc["x-draqen-stability"] == designedStability && !ds.keepDesigned {
		return nil // every operation was checked above; none has a handler yet, so no route is generated (the boot refuses routes without one)
	}
	return out
}

// Load reads every contract file, rejects duplicates and returns entries sorted by pattern then method.
func Load(files []string, defPrefix string, p *Problems) []Entry {
	return load(newDocSet(), files, defPrefix, p)
}

// LoadStrict is Load plus the x-cost and item_param checks, which also apply to designed fragments.
func LoadStrict(files []string, defPrefix string, p *Problems) []Entry {
	ds := newDocSet()
	ds.strict = true
	return load(ds, files, defPrefix, p)
}

// LoadWithDesigned is LoadStrict that also returns the entries of designed fragments (for validation only, never for emission).
func LoadWithDesigned(files []string, defPrefix string, p *Problems) []Entry {
	ds := newDocSet()
	ds.strict, ds.keepDesigned = true, true
	return load(ds, files, defPrefix, p)
}

func load(ds *docSet, files []string, defPrefix string, p *Problems) []Entry {
	var all []Entry
	for _, f := range files {
		data, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			p.errf(f, "%v", err)
			continue
		}
		all = append(all, parseDocWith(ds, filepath.ToSlash(f), data, defPrefix, p)...)
	}
	ids, shapes := map[string]string{}, map[string]string{}
	for _, e := range all {
		r := e.Route
		where := r.Method + " " + r.Pattern
		if prev, dup := ids[r.OperationID]; dup {
			p.errf(where, "duplicate operationId %q (also %s)", r.OperationID, prev)
		}
		ids[r.OperationID] = where
		shape := r.Method + " " + paramRe.ReplaceAllString(r.Pattern, "{}")
		if prev, dup := shapes[shape]; dup {
			p.errf(where, "duplicate path and method (also %s)", prev)
		}
		shapes[shape] = where
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i].Route, all[j].Route
		if a.Pattern != b.Pattern {
			return a.Pattern < b.Pattern
		}
		return a.Method < b.Method
	})
	return all
}

func expand(patterns string) ([]string, error) {
	var files []string
	for _, pat := range strings.Split(patterns, ",") {
		m, err := filepath.Glob(strings.TrimSpace(pat))
		if err != nil {
			return nil, err
		}
		for _, f := range m {
			if !generatedArtifacts[filepath.Base(f)] {
				files = append(files, f)
			}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no contract files match %q", patterns)
	}
	sort.Strings(files)
	return files, nil
}
