package filter

import (
	"encoding/json"
	"fmt"
	"sort"
)

// scope is the registry a filter object is checked against: the entity registry (custom fields allowed when the entity has them) or
// the sub registry of a relation.
type scope struct {
	path   string // relation path from the root, without and/or: the identity of a join
	fields []Field
	custom bool
}

type walker struct {
	ctx         Ctx
	probs       []Problem
	cmp, exists int
	joins       map[string]bool
	deep        bool
}

func (w *walker) add(path, code, msg string, args ...any) {
	w.probs = append(w.probs, Problem{Path: path, Code: code, Message: fmt.Sprintf(msg, args...)})
}

// Validate checks ast against the registry of e and the limits, and returns it in normal form with its hash. It reports every problem
// at once (RULE-11) and never mutates ast. Paths are `filter` plus the location. On any problem the Normalized value is the zero value.
func Validate(ctx Ctx, e Entity, ast AST) (Normalized, []Problem) {
	if !e.Valid() {
		return Normalized{}, []Problem{{Path: "entity_type", Code: CodeBadValue, Message: "unknown entity type"}}
	}
	b, err := json.Marshal(ast)
	if err != nil {
		return Normalized{}, []Problem{{Path: "filter", Code: CodeBadShape, Message: "not a JSON document"}}
	}
	if len(b) > MaxBytes {
		return Normalized{}, []Problem{{Path: "filter", Code: CodeTooLarge, Message: fmt.Sprintf("larger than %d bytes", MaxBytes)}}
	}
	w := &walker{ctx: ctx, joins: map[string]bool{}}
	w.filter(scope{fields: Registry(e), custom: SupportsCustom(e)}, ast, "filter", 1, 0)
	if w.cmp > MaxComparators {
		w.add("filter", CodeTooManyCmp, "more than %d comparators", MaxComparators)
	}
	if w.exists > MaxExists {
		w.add("filter", CodeTooManyExists, "more than %d EXISTS subqueries", MaxExists)
	}
	if len(w.joins) > MaxToOneJoins {
		w.add("filter", CodeTooManyJoins, "more than %d to-one joins", MaxToOneJoins)
	}
	if len(w.probs) > 0 {
		return Normalized{}, w.probs
	}
	n := Normalize(ast)
	return Normalized{AST: n, Hash: Hash(n)}, nil
}

func (w *walker) filter(sc scope, f map[string]any, path string, depth, rel int) {
	if depth > MaxDepth || rel > MaxRelationDepth {
		if !w.deep {
			w.deep = true
			w.add(path, CodeTooDeep, "nested deeper than %d levels (%d relation levels)", MaxDepth, MaxRelationDepth)
		}
		return
	}
	for _, k := range sortedKeys(f) {
		p := path + "." + k
		switch k {
		case "and", "or":
			w.combinator(sc, k, f[k], path, depth, rel)
		default:
			fd, ok := w.resolve(sc, k, p)
			if !ok {
				continue
			}
			w.field(sc, fd, f[k], p, depth, rel)
		}
	}
}

func (w *walker) combinator(sc scope, k string, v any, path string, depth, rel int) {
	p := path + "." + k
	arr, ok := v.([]any)
	if !ok {
		w.add(p, CodeBadShape, "%s takes an array of filters", k)
		return
	}
	if len(arr) > MaxCombinatorSize {
		w.add(p, CodeTooManyCmp, "%s has more than %d elements", k, MaxCombinatorSize)
		return
	}
	if k == "or" && len(arr) == 0 {
		w.add(p, CodeEmptyOr, "or needs at least one filter")
	}
	for i, el := range arr {
		ep := fmt.Sprintf("%s[%d]", p, i)
		m, ok := el.(map[string]any)
		if !ok {
			w.add(ep, CodeBadShape, "a filter is an object")
			continue
		}
		w.filter(sc, m, ep, depth+1, rel)
	}
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
