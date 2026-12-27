package filter

import "fmt"

// custom compiles a visible custom field from the JSONB document. The key is an
// argument, never an SQL identifier, so hostile field names cannot change SQL.
func (m *emitter) custom(key string, value any) (string, error) {
	name, ok := customKey(key)
	if !ok || m.cc.Access.Custom == nil {
		return "", fmt.Errorf("%w: custom field", ErrNotCompilable)
	}
	def, ok := m.cc.Access.Custom.Lookup(name)
	if !ok || def.Archived || !def.Viewable {
		return "", bad("unknown custom field %q", key)
	}
	fd, ok := customField(key, def.Type)
	if !ok {
		return "", fmt.Errorf("%w: custom field %s", ErrNotCompilable, key)
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return "", bad("the value of %q is a comparator object", key)
	}
	ref := colRef{expr: "(i.custom ->> " + m.b.Arg(name) + ")"}
	if fd.Type == TNumber {
		ref.expr = "NULLIF(" + ref.expr + ", '')::numeric"
	}
	if fd.Type == TDate {
		ref.expr = "NULLIF(" + ref.expr + ", '')::date"
	}
	var parts []string
	for _, op := range sortedKeys(obj) {
		s, err := m.compare(fd, ref, op, obj[op])
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	return joinSQL(parts, " AND ", "TRUE"), nil
}
