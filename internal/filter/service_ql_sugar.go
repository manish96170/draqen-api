package filter

import "strings"

// relSugar returns the nested field a bare value of a relation key is compared on (F07 8.4.2 field sugar): "" compares the id
// comparators of the key itself (team:DQ, parent:DQ-12, cycle:current), "id" is for me and uuids, "type" for status categories and
// "name" for everything else. The printer asks the same function, so a printed value always parses back to the same path.
func relSugar(fd Field, raw string) string {
	sub, ok := NestedFields(fd.Nested)
	if fd.Nested == "" || !ok || fd.Type == TTeam {
		return ""
	}
	l := strings.ToLower(raw)
	_, hasName := find(sub, "name")
	if fd.Type == TStatus {
		for _, k := range []string{"type", "category"} {
			if sf, ok := find(sub, k); ok && has(sf.Values, l) {
				return k
			}
		}
	}
	if fd.Type == TCycle && (l == "current" || l == "next" || l == "previous") {
		return ""
	}
	if fd.Type == TUser && l == "me" || hasName && uuidRe.MatchString(raw) {
		return "id"
	}
	if hasName {
		return "name"
	}
	return ""
}

// sugarValue is the value stored for a sugared path: status categories are lower case (enum values).
func sugarValue(path, raw string) string {
	if path == "type" || path == "category" {
		return strings.ToLower(raw)
	}
	return raw
}

func subField(fd Field, path string) (Field, bool) {
	sub, ok := NestedFields(fd.Nested)
	if !ok {
		return Field{}, false
	}
	f, ok := find(sub, path)
	return f, ok
}
