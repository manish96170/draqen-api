package filter

import "strings"

// ParseResponse is the body of POST /v1/filters/parse (schema ParseResponse). Text is the canonical query text and FilterHash the hash
// of the normal form; both are set only when the input has no diagnostics (a partial AST has no canonical identity).
type ParseResponse struct {
	AST             AST    `json:"ast,omitempty"`
	Text            string `json:"text,omitempty"`
	Diagnostics     []Diag `json:"diagnostics"`
	Warnings        []Diag `json:"warnings,omitempty"`
	FilterHash      string `json:"filter_hash,omitempty"`
	RegistryVersion string `json:"registry_version"`
}

// ValidateResponse is the body of POST /v1/filters/validate (schema ValidateResponse).
type ValidateResponse struct {
	Valid             bool   `json:"valid"`
	Filter            AST    `json:"filter,omitempty"`
	Problems          []Diag `json:"problems"`
	Warnings          []Diag `json:"warnings,omitempty"`
	LocalCompleteHint bool   `json:"local_complete_hint"`
}

// problemDiags maps Validate problems to the Diag shape of the contract (capped like the parser: 50). Offsets are 0 (an AST has no text
// span) and the dotted location is the `path` argument.
func problemDiags(ps []Problem) []Diag {
	if len(ps) > maxDiags {
		ps = ps[:maxDiags]
	}
	out := make([]Diag, len(ps))
	for i, p := range ps {
		d := Diag{Code: p.Code, Message: p.Message, MessageKey: "filter.error." + strings.TrimPrefix(p.Code, "filter.")}
		if p.Path != "" {
			d.Args = map[string]string{"path": p.Path}
		}
		out[i] = d
	}
	return out
}

// localComplete reports whether every field the document names can be evaluated by the client engine (the fields' local flag).
func localComplete(e Entity, vc Ctx, ast AST) bool {
	fields := Registry(e)
	var walk func(m map[string]any, depth int) bool
	walk = func(m map[string]any, depth int) bool {
		if depth > MaxDepth {
			return false
		}
		for k, v := range m {
			if k == "and" || k == "or" {
				list, _ := v.([]any)
				for _, it := range list {
					sub, _ := it.(map[string]any)
					if !walk(sub, depth+1) {
						return false
					}
				}
				continue
			}
			if _, ok := customKey(k); ok {
				continue
			}
			f, ok := find(fields, k)
			if !ok || !f.Local {
				return false
			}
		}
		return true
	}
	return walk(ast, 1)
}
