package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const refPrefix = "#/components/schemas/"
const respPrefix = "#/components/responses/"

// refName turns a schema $ref into its stable name: components/schemas refs become the bare name,
// any other pointer (external file or other local path) is kept verbatim.
func refName(ref string) string { return strings.TrimPrefix(ref, refPrefix) }

// mediaSchemas names the schemas of all media types of one content map, sorted and de-duplicated.
// A schema without $ref is "inline". Empty means no content.
func mediaSchemas(content any) []string {
	c, _ := content.(map[string]any)
	seen := map[string]bool{}
	var out []string
	for _, media := range c {
		m, _ := media.(map[string]any)
		s, ok := m["schema"].(map[string]any)
		if !ok {
			continue
		}
		name := "inline"
		if ref, isRef := s["$ref"].(string); isRef {
			name = refName(ref)
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// schemas returns the request schema and "status:Schema,..." for the responses, sorted.
// Several media types with different schemas join with "|". Response $refs resolve against the same document.
func schemas(op, doc map[string]any, loc string, p *Problems) (string, string) {
	body, _ := op["requestBody"].(map[string]any)
	if ref, ok := body["$ref"].(string); ok {
		p.errf(loc, "requestBody $ref %s is not supported", ref)
	}
	req := strings.Join(mediaSchemas(body["content"]), "|")
	resps, _ := op["responses"].(map[string]any)
	var parts []string
	for status, v := range resps {
		r, _ := v.(map[string]any)
		if ref, ok := r["$ref"].(string); ok {
			r = localResponse(doc, ref)
			if r == nil {
				p.errf(loc, "response %s $ref %s cannot be resolved locally", status, ref)
				continue
			}
		}
		if n := mediaSchemas(r["content"]); len(n) > 0 {
			parts = append(parts, status+":"+strings.Join(n, "|"))
		}
	}
	sort.Strings(parts)
	return req, strings.Join(parts, ",")
}

func localResponse(doc map[string]any, ref string) map[string]any {
	name, ok := strings.CutPrefix(ref, respPrefix)
	if !ok {
		return nil
	}
	comps, _ := doc["components"].(map[string]any)
	rs, _ := comps["responses"].(map[string]any)
	r, _ := rs[name].(map[string]any)
	return r
}

// parseBytes reads x-body-limit: an integer or a string such as 64KiB or 2MiB.
func parseBytes(v any) (int64, error) {
	if n, ok := v.(int); ok && n > 0 {
		return int64(n), nil
	}
	s, ok := v.(string)
	if ok {
		for suf, mult := range map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20, "B": 1} {
			if num, cut := strings.CutSuffix(s, suf); cut {
				if n, err := strconv.ParseInt(num, 10, 64); err == nil && n > 0 {
					return n * mult, nil
				}
			}
		}
	}
	return defaultBodyLimit, fmt.Errorf("x-body-limit must be a positive integer or N, NKiB, NMiB (got %v)", v)
}
