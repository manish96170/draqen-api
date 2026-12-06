package merge

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Param is one parameter of an operation, with a component $ref already resolved.
type Param struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
}

// Operation is one row of operations.json, the input of the SDK generators and the CLI command generator (F28 8.3).
type Operation struct {
	OperationID string   `json:"operation_id"`
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Module      string   `json:"module"`
	Tags        []string `json:"tags"`
	Params      []Param  `json:"params"`
	Paginated   bool     `json:"paginated"`
	Filter      string   `json:"filter,omitempty"`
	Idempotent  bool     `json:"idempotent"`
	Permissions []string `json:"permissions"`
	BodySchema  string   `json:"body_schema,omitempty"`
	Internal    bool     `json:"internal"`
}

// Operations lists every operation of the merged document, ordered by operationId.
func (r *Result) Operations() []Operation {
	comps, _ := r.Doc["components"].(map[string]any)
	out := make([]Operation, 0, len(r.Ops))
	for _, rec := range r.Ops {
		op := rec.op
		item, _ := r.Doc["paths"].(map[string]any)[rec.path].(map[string]any)
		ps := params(comps, item["parameters"], op["parameters"])
		o := Operation{OperationID: rec.id, Method: rec.method, Path: rec.path, Module: rec.module, Tags: strs(op["tags"]),
			Params: ps, Paginated: op["x-draqen-paginated"] == true || (has(ps, "first") && has(ps, "after")),
			Idempotent: op["x-idempotent"] == true, Permissions: permissions(op), BodySchema: bodySchema(op), Internal: op["x-internal"] == true}
		o.Filter, _ = op["x-draqen-filter"].(string)
		out = append(out, o)
	}
	return out
}

// OperationsJSON renders operations.json.
func (r *Result) OperationsJSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(map[string]any{"operations": r.Operations()})
	return b.Bytes(), err
}

func params(comps map[string]any, lists ...any) []Param {
	out := []Param{}
	idx := map[string]int{}
	for _, l := range lists {
		items, _ := l.([]any)
		for _, x := range items {
			m, _ := x.(map[string]any)
			if ref, ok := m["$ref"].(string); ok {
				name := ref[strings.LastIndex(ref, "/")+1:]
				m, _ = comps["parameters"].(map[string]any)[name].(map[string]any)
			}
			p := Param{}
			p.Name, _ = m["name"].(string)
			p.In, _ = m["in"].(string)
			p.Required, _ = m["required"].(bool)
			if i, dup := idx[p.In+" "+p.Name]; dup {
				out[i] = p
				continue
			}
			idx[p.In+" "+p.Name] = len(out)
			out = append(out, p)
		}
	}
	return out
}

func has(ps []Param, name string) bool {
	for _, p := range ps {
		if p.In == "query" && p.Name == name {
			return true
		}
	}
	return false
}

// permissions reads x-permissions, and the alias x-permission that F28 8.2 and the routes generator both accept.
func permissions(op map[string]any) []string {
	if v, ok := op["x-permissions"]; ok {
		return strs(v)
	}
	if s, ok := op["x-permission"].(string); ok {
		return []string{s}
	}
	return []string{}
}

func bodySchema(op map[string]any) string {
	body, _ := op["requestBody"].(map[string]any)
	content, _ := body["content"].(map[string]any)
	js, _ := content["application/json"].(map[string]any)
	schema, _ := js["schema"].(map[string]any)
	ref, _ := schema["$ref"].(string)
	return ref[strings.LastIndex(ref, "/")+1:]
}

func strs(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
