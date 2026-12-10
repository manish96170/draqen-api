package issueviews

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type kind int

const (
	kString kind = iota
	kInt
	kBool
	kArray
	kObject // closed: only the keys of props
	kMap    // free keys, every value matches item
	kOpaque // any object, at most max properties
)

// rule is the small subset of JSON schema the DisplayOptions component of contract/issue-views-display.yaml uses.
type rule struct {
	kind     kind
	enum     []string
	min, max int64 // kInt bounds; kString max length; kArray/kMap/kOpaque max count
	nullable bool
	item     *rule
	props    map[string]rule
	required []string
}

// Display is a decoded display options document (numbers are json.Number so Go and TS compare equal).
type Display map[string]any

// problems collects field errors in a stable order.
type problems struct{ list []apperr.FieldError }

func (p *problems) add(path, code, msg string) {
	p.list = append(p.list, apperr.FieldError{Path: path, Code: code, Message: msg})
}

// check validates v against r and appends findings under path.
func (p *problems) check(path string, v any, r rule) {
	if v == nil {
		if !r.nullable {
			p.add(path, "invalid_type", "null is not allowed here.")
		}
		return
	}
	switch r.kind {
	case kString:
		p.checkString(path, v, r)
	case kInt:
		p.checkInt(path, v, r)
	case kBool:
		if _, ok := v.(bool); !ok {
			p.add(path, "invalid_type", "Expected a boolean.")
		}
	case kArray:
		p.checkArray(path, v, r)
	default:
		p.checkObject(path, v, r)
	}
}

func (p *problems) checkString(path string, v any, r rule) {
	s, ok := v.(string)
	switch {
	case !ok:
		p.add(path, "invalid_type", "Expected a string.")
	case r.enum != nil && !contains(r.enum, s):
		p.add(path, "invalid_value", fmt.Sprintf("Must be one of %v.", r.enum))
	case r.max > 0 && int64(len([]rune(s))) > r.max:
		p.add(path, "too_long", fmt.Sprintf("At most %d characters.", r.max))
	}
}

func (p *problems) checkInt(path string, v any, r rule) {
	n, ok := v.(json.Number)
	i, err := n.Int64()
	switch {
	case !ok || err != nil:
		p.add(path, "invalid_type", "Expected an integer.")
	case i < r.min || (r.max > 0 && i > r.max):
		p.add(path, "out_of_range", fmt.Sprintf("Must be between %d and %d.", r.min, r.max))
	}
}

func (p *problems) checkArray(path string, v any, r rule) {
	a, ok := v.([]any)
	if !ok {
		p.add(path, "invalid_type", "Expected an array.")
		return
	}
	if int64(len(a)) > r.max {
		p.add(path, "too_many", fmt.Sprintf("At most %d items.", r.max))
		return
	}
	for i, e := range a {
		p.check(fmt.Sprintf("%s[%d]", path, i), e, *r.item)
	}
}

func (p *problems) checkObject(path string, v any, r rule) {
	m, ok := v.(map[string]any)
	if !ok {
		p.add(path, "invalid_type", "Expected an object.")
		return
	}
	if r.kind == kOpaque || r.kind == kMap {
		if int64(len(m)) > r.max {
			p.add(path, "too_many", fmt.Sprintf("At most %d properties.", r.max))
			return
		}
	}
	for _, k := range sortedKeys(m) {
		sub := path + "." + k
		switch {
		case r.kind == kMap:
			p.check(sub, m[k], *r.item)
		case r.kind == kObject:
			pr, known := r.props[k]
			if !known {
				p.add(sub, "unknown_key", "Unknown key.")
				continue
			}
			p.check(sub, m[k], pr)
		}
	}
	for _, k := range r.required {
		if _, ok := m[k]; !ok {
			p.add(path+"."+k, "required", "Required.")
		}
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(l []string, s string) bool {
	for _, e := range l {
		if e == s {
			return true
		}
	}
	return false
}
