package main

import (
	"encoding/json"

	"gopkg.in/yaml.v3"
)

func str(file string, f map[string]*yaml.Node, key string, req bool, errs *[]error) string {
	n, ok := f[key]
	if !ok {
		if req {
			*errs = append(*errs, errAt(file, 1, "missing required field %q", key))
		}
		return ""
	}
	if n.Kind != yaml.ScalarNode || n.Tag != "!!str" || n.Value == "" {
		*errs = append(*errs, errAt(file, n.Line, "field %q must be a non-empty string", key))
		return ""
	}
	return n.Value
}

func boolean(file string, f map[string]*yaml.Node, key string, def bool, errs *[]error) bool {
	n, ok := f[key]
	if !ok {
		return def
	}
	var b bool
	if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" || n.Decode(&b) != nil {
		*errs = append(*errs, errAt(file, n.Line, "field %q must be true or false", key))
	}
	return b
}

func strList(file string, f map[string]*yaml.Node, key string, errs *[]error) []string {
	n, ok := f[key]
	if !ok {
		return nil
	}
	return seqStrings(file, n, key, errs)
}

func seqStrings(file string, n *yaml.Node, key string, errs *[]error) []string {
	var out []string
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		*errs = append(*errs, errAt(file, n.Line, "%q must be a non-empty list of strings", key))
		return nil
	}
	for _, c := range n.Content {
		if c.Kind != yaml.ScalarNode || c.Tag != "!!str" || c.Value == "" {
			*errs = append(*errs, errAt(file, c.Line, "%q entries must be non-empty strings", key))
			continue
		}
		out = append(out, c.Value)
	}
	return out
}

// jsonOf decodes a node and re-encodes it as canonical (sorted-key) JSON.
func jsonOf(file string, n *yaml.Node, key string, errs *[]error) (string, any) {
	var v any
	if err := n.Decode(&v); err != nil {
		*errs = append(*errs, errAt(file, n.Line, "field %q: %v", key, err))
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		*errs = append(*errs, errAt(file, n.Line, "field %q is not representable as JSON: %v", key, err))
		return "", nil
	}
	return string(b), v
}
