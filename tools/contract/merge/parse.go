package merge

import (
	"bytes"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

var (
	errComplex  = errors.New("YAML too complex")
	errMergeKey = errors.New("YAML merge key")
)

// Limits of one document: nodes reached through aliases, nesting depth.
const (
	maxAliasNodes = 50_000
	maxDepth      = 500
)

// Parse decodes one YAML document into maps, slices and scalars. Duplicate mapping keys are an error and timestamps stay strings.
// A YAML merge key (<<) is an error, so the document parsed here is the one a later reader sees. Aliases are expanded within a budget; an alias that contains itself or expands to too many nodes fails with errComplex.
func Parse(raw []byte) (map[string]any, error) {
	var n yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(raw)).Decode(&n); err != nil {
		return nil, err
	}
	w := &walker{open: map[*yaml.Node]bool{}}
	v, err := w.toAny(&n, 0, false)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("the document is not a mapping")
	}
	return m, nil
}

type walker struct {
	aliased int
	open    map[*yaml.Node]bool // alias targets being expanded
}

func (w *walker) toAny(n *yaml.Node, depth int, viaAlias bool) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("%w: nesting deeper than %d", errComplex, maxDepth)
	}
	if viaAlias {
		if w.aliased++; w.aliased > maxAliasNodes {
			return nil, fmt.Errorf("%w: aliases expand to more than %d nodes", errComplex, maxAliasNodes)
		}
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, fmt.Errorf("empty document")
		}
		return w.toAny(n.Content[0], depth+1, viaAlias)
	case yaml.AliasNode:
		if w.open[n.Alias] {
			return nil, fmt.Errorf("%w: an alias contains itself", errComplex)
		}
		w.open[n.Alias] = true
		defer delete(w.open, n.Alias)
		return w.toAny(n.Alias, depth+1, true)
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if n.Content[i].Tag == "!!merge" || k == "<<" {
				return nil, fmt.Errorf("%w: line %d: the key << is not allowed (it would change the effective document)", errMergeKey, n.Content[i].Line)
			}
			if _, dup := m[k]; dup {
				return nil, fmt.Errorf("line %d: duplicate key %q", n.Content[i].Line, k)
			}
			v, err := w.toAny(n.Content[i+1], depth+1, viaAlias)
			if err != nil {
				return nil, err
			}
			m[k] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := w.toAny(c, depth+1, viaAlias)
			if err != nil {
				return nil, err
			}
			s = append(s, v)
		}
		return s, nil
	}
	if n.Tag == "!!timestamp" {
		return n.Value, nil
	}
	var v any
	return v, n.Decode(&v)
}
