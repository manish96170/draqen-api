package config

import (
	"reflect"
	"sort"
	"strconv"
)

// absent marks a member that does not exist in one of the three documents (a JSON null is a value, not an absence).
type absent struct{}

// merge3 is the three-way merge of base, live and draft. Where only one side changed, that side wins; where both changed the same value
// alike, it stays; where both changed it differently the draft wins and the JSON pointer is reported as a conflict. Objects merge member by
// member, arrays of equal length element by element, anything else as one value. Both sides must have started from an object (or array) for it to be
// merged: a type change, or two independent replacements of what was a scalar or absent, is a conflict.
func merge3(path string, base, live, draft any, out *[]Conflict) any {
	switch {
	case reflect.DeepEqual(draft, base):
		return live
	case reflect.DeepEqual(live, base), reflect.DeepEqual(live, draft):
		return draft
	}
	lm, lok := live.(map[string]any)
	dm, dok := draft.(map[string]any)
	if bm, bok := base.(map[string]any); lok && dok && bok {
		return mergeObject(path, bm, lm, dm, out)
	}
	la, lok := live.([]any)
	da, dok := draft.([]any)
	if ba, bok := base.([]any); lok && dok && bok && len(la) == len(da) && len(ba) == len(da) {
		res := make([]any, len(da))
		for i := range da {
			res[i] = merge3(path+"/"+strconv.Itoa(i), ba[i], la[i], da[i], out)
		}
		return res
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
