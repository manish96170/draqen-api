package merge

import "strings"

// deref follows $ref chains into components[kind] until a non-reference object, with a cycle guard. A broken chain gives nil.
func deref(comps map[string]any, v any, kind string) map[string]any {
	prefix, seen := "#/components/"+kind+"/", map[string]bool{}
	for {
		m, _ := v.(map[string]any)
		ref, isRef := m["$ref"].(string)
		if !isRef {
			return m
		}
		name, ok := strings.CutPrefix(ref, prefix)
		if !ok || seen[ref] {
			return nil
		}
		seen[ref] = true
		items, _ := comps[kind].(map[string]any)
		if v, ok = items[name]; !ok {
			return nil
		}
	}
}

// bodySchema is the name of the schema of the application/json request body, following a requestBody $ref chain and schema aliases.
func bodySchema(comps map[string]any, op map[string]any) string {
	body := deref(comps, op["requestBody"], "requestBodies")
	content, _ := body["content"].(map[string]any)
	js, _ := content["application/json"].(map[string]any)
	schema, _ := js["schema"].(map[string]any)
	name, seen := "", map[string]bool{}
	for {
		ref, ok := schema["$ref"].(string)
		n, isSchema := strings.CutPrefix(ref, "#/components/schemas/")
		if !ok || !isSchema || seen[n] {
			return name
		}
		seen[n] = true
		name = n
		schemas, _ := comps["schemas"].(map[string]any)
		schema, _ = schemas[n].(map[string]any)
		if _, alias := schema["$ref"]; !alias || len(schema) != 1 {
			return name
		}
	}
}
