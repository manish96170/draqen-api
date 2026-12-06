package merge

import "strings"

// deref follows $ref chains of any local JSON pointer (for example #/components/pathItems/T/parameters/0) until a non-reference
// object, with a cycle guard. A broken chain gives nil.
func deref(doc map[string]any, v any) map[string]any {
	seen := map[string]bool{}
	for {
		m, _ := v.(map[string]any)
		ref, isRef := m["$ref"].(string)
		if !isRef {
			return m
		}
		ptr, local := strings.CutPrefix(ref, "#")
		if !local || seen[ref] {
			return nil
		}
		seen[ref] = true
		var ok bool
		if v, ok = resolvePointer(doc, ptr); !ok {
			return nil
		}
	}
}

// bodySchema is the name of the schema of the application/json request body, following a requestBody $ref chain and schema aliases.
func bodySchema(doc map[string]any, op map[string]any) string {
	comps, _ := doc["components"].(map[string]any)
	body := deref(doc, op["requestBody"])
	content, _ := body["content"].(map[string]any)
	js, _ := content["application/json"].(map[string]any)
	schema, _ := js["schema"].(map[string]any)
	name, seen := "", map[string]bool{}
	for {
		ref, ok := schema["$ref"].(string)
		kind, n, isComp := componentKey(ref)
		if !ok || !isComp || kind != "schemas" || seen[n] {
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
