package main

import "strings"

// maxSchemaDepth bounds the $ref and composition chain followed when looking for a request body property.
const maxSchemaDepth = 8

// checkCostSpec validates the x-cost of one operation in the strict loads: an authenticated operation declares x-cost, and an
// item_param names a query parameter or a top-level request body property and comes with a per_item rate.
func checkCostSpec(loc string, op, pathItem, doc map[string]any, file string, ds *docSet, p *Problems) {
	raw, has := op["x-cost"]
	if !has {
		if !publicOp(op) {
			p.errf(loc, "authenticated operation needs x-cost")
		}
		return
	}
	spec, err := parseCost(raw)
	if err != nil || spec.ItemParam == "" {
		return // parseOp already reported a malformed x-cost
	}
	if spec.PerItem <= 0 {
		p.errf(loc, "x-cost.item_param %q needs per_item > 0", spec.ItemParam)
	}
	if queryParams(op, pathItem, doc, file, ds)[spec.ItemParam] || bodyProps(op, doc, file, ds)[spec.ItemParam] {
		return
	}
	p.errf(loc, "x-cost.item_param %q is neither a query parameter nor a request body property of the operation", spec.ItemParam)
}

func publicOp(op map[string]any) bool {
	if a, ok := op["x-auth"].(string); ok {
		return a == "public"
	}
	sec, ok := op["security"].([]any)
	return ok && len(sec) == 0
}

// lookup follows a $ref of the form #/components/<kind>/Name or file.yaml#/components/<kind>/Name, one hop.
func lookup(ref, kind string, doc map[string]any, file string, ds *docSet) (map[string]any, map[string]any, string) {
	name, ptr, _ := strings.Cut(ref, "#")
	tdoc, tfile := doc, file
	if name != "" {
		path, err := siblingPath(file, name)
		if err != nil {
			return nil, nil, file
		}
		d, err := ds.load(path)
		if err != nil {
			return nil, nil, file
		}
		tdoc, tfile = d, path
	}
	key, ok := strings.CutPrefix(ptr, "/components/"+kind+"/")
	if !ok {
		return nil, nil, file
	}
	comps, _ := tdoc["components"].(map[string]any)
	group, _ := comps[kind].(map[string]any)
	m, _ := group[key].(map[string]any)
	return m, tdoc, tfile
}

func queryParams(op, pathItem, doc map[string]any, file string, ds *docSet) map[string]bool {
	out := map[string]bool{}
	for _, list := range []any{pathItem["parameters"], op["parameters"]} {
		items, _ := list.([]any)
		for _, it := range items {
			prm, _ := it.(map[string]any)
			if ref, ok := prm["$ref"].(string); ok {
				prm, _, _ = lookup(ref, "parameters", doc, file, ds)
			}
			if name, _ := prm["name"].(string); name != "" && prm["in"] == "query" {
				out[name] = true
			}
		}
	}
	return out
}

func bodyProps(op, doc map[string]any, file string, ds *docSet) map[string]bool {
	out := map[string]bool{}
	body, _ := op["requestBody"].(map[string]any)
	content, _ := body["content"].(map[string]any)
	for _, media := range content {
		m, _ := media.(map[string]any)
		s, _ := m["schema"].(map[string]any)
		collectProps(s, doc, file, ds, 0, out)
	}
	return out
}

func collectProps(s, doc map[string]any, file string, ds *docSet, depth int, out map[string]bool) {
	if s == nil || depth > maxSchemaDepth {
		return
	}
	if ref, ok := s["$ref"].(string); ok {
		t, tdoc, tfile := lookup(ref, "schemas", doc, file, ds)
		collectProps(t, tdoc, tfile, ds, depth+1, out)
		return
	}
	props, _ := s["properties"].(map[string]any)
	for k := range props {
		out[k] = true
	}
	for _, key := range []string{"allOf", "oneOf", "anyOf"} {
		subs, _ := s[key].([]any)
		for _, sub := range subs {
			m, _ := sub.(map[string]any)
			collectProps(m, doc, file, ds, depth+1, out)
		}
	}
}
