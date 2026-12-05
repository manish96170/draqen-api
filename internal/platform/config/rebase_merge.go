package config

import (
	"encoding/json"
	"reflect"
	"sort"
)

// absent marks a member that does not exist in one of the three documents (a JSON null is a value, not an absence).
type absent struct{}

// merge3 is the three-way merge of base, live and draft. Where only one side changed, that side wins; where both changed the same value
// alike, it stays; where both changed it differently the draft wins and the JSON pointer is reported as a conflict. Objects merge member by
// member; arrays and every other value are ONE value (an index-wise merge would pair elements a reorder moved), so an array both sides changed
// differently is a conflict at its pointer. Both sides must have started from an object (or array) for it to be
// merged: a type change, or two independent replacements of what was a scalar or absent, is a conflict.
func merge3(path string, base, live, draft any, out *[]Conflict) any {
	switch {
	case same(draft, base):
		return live
	case same(live, base), same(live, draft):
		return draft
	}
	lm, lok := live.(map[string]any)
	dm, dok := draft.(map[string]any)
	if bm, bok := base.(map[string]any); lok && dok && bok {
		return mergeObject(path, bm, lm, dm, out)
	}
	*out = append(*out, Conflict{Pointer: path})
	return draft
}

func get(m map[string]any, k string) any {
	if v, ok := m[k]; ok {
		return v
	}
	return absent{}
}

func mergeObject(path string, base, live, draft map[string]any, out *[]Conflict) any {
	keys := map[string]bool{}
	for _, m := range []map[string]any{base, live, draft} {
		for k := range m {
			keys[k] = true
		}
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	res := map[string]any{}
	for _, k := range names {
		v := merge3(path+"/"+escapePointer(k), get(base, k), get(live, k), get(draft, k), out)
		if _, gone := v.(absent); !gone {
			res[k] = v
		}
	}
	return res
}

// same compares two decoded values by VALUE, as the checksum does: 1 and 1.0 and 1e0 are equal, -0 equals 0, member order does not matter. It falls back
// to structural equality for what has no canonical form (which Save refuses to store anyway).
func same(a, b any) bool {
	_, aGone := a.(absent)
	_, bGone := b.(absent)
	if aGone || bGone {
		return aGone && bGone
	}
	ca, ea := canonOf(a)
	cb, eb := canonOf(b)
	if ea != nil || eb != nil {
		return reflect.DeepEqual(a, b)
	}
	return string(ca) == string(cb)
}

func canonOf(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	c, _, err := Canonical(raw)
	return c, err
}
