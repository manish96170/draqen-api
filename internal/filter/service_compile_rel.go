package filter

import "fmt"

// relation emits the nested relation forms. Relation names and every SQL identifier
// below are closed registry maps; values are still bound by the shared builder.
func (m *emitter) relation(fd Field, nested map[string]any, q string) (string, error) {
	base, alias, fields, err := relationTarget(fd.Nested)
	if err != nil {
		return "", err
	}
	pred, err := m.relationObject(fd.Nested, fields, alias, nested)
	if err != nil {
		return "", err
	}
	if fd.Cardinality != "many" {
		if fd.Key != "state" {
			return "", fmt.Errorf("%w: nested relation %s", ErrNotCompilable, fd.Key)
		}
		m.nExists++
		return "EXISTS (SELECT 1 FROM " + base + " " + alias + " WHERE " + alias + ".workspace_id = " + m.wsArg() + " AND " + alias + ".id = i.status_id AND " + pred + ")", nil
	}
	r := fd.Key
	if r == "assignees" {
		r = "assignee"
	}
	join, ok := relationJoin[r]
	if !ok {
		return "", fmt.Errorf("%w: nested relation %s", ErrNotCompilable, fd.Key)
	}
	m.nExists++
	inner := "SELECT 1 FROM " + join.table + " r JOIN " + base + " " + alias + " ON " + alias + ".id = r." + join.fk
	where := " WHERE r.workspace_id = " + m.wsArg() + " AND r.issue_id = i.id"
	if join.targetWorkspace {
		where += " AND " + alias + ".workspace_id = " + m.wsArg()
	}
	switch q {
	case "some":
		return "EXISTS (" + inner + where + " AND " + pred + ")", nil
	case "none":
		return "NOT EXISTS (" + inner + where + " AND " + pred + ")", nil
	case "every":
		return "NOT EXISTS (" + inner + where + " AND NOT COALESCE((" + pred + "), false))", nil
	}
	return "", bad("unknown quantifier %q", q)
}

func (m *emitter) relationObject(name string, fs []Field, alias string, f map[string]any) (string, error) {
	parts := make([]string, 0, len(f))
	for _, k := range sortedKeys(f) {
		fd, ok := find(fs, k)
		if !ok {
			return "", bad("unknown nested field %q", k)
		}
		obj, ok := f[k].(map[string]any)
		if !ok {
			return "", bad("the value of %q is a comparator object", k)
		}
		col, ok := relationColumns[name+"/"+k]
		if !ok {
			return "", fmt.Errorf("%w: nested field %s", ErrNotCompilable, k)
		}
		for _, op := range sortedKeys(obj) {
			s, err := m.compare(fd, colRef{expr: alias + "." + col}, op, obj[op])
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
	}
	return joinSQL(parts, " AND ", "TRUE"), nil
}

type relJoin struct {
	table, fk       string
	targetWorkspace bool
}

var relationJoin = map[string]relJoin{
	"assignee": {"issue_assignees", "user_id", false},
	"labels":   {"issue_labels", "label_id", true},
}

var relationColumns = map[string]string{
	"user/id": "id", "user/name": "name", "label/id": "id", "label/name": "name",
	"label/is_customer_visible": "is_customer_visible", "state/id": "id", "state/name": "name_default", "state/type": "category",
}

func relationTarget(name string) (string, string, []Field, error) {
	fs, ok := NestedFields(name)
	if !ok {
		return "", "", nil, bad("unknown relation %q", name)
	}
	switch name {
	case "user":
		return "users", "u", fs, nil
	case "label":
		return "labels", "l", fs, nil
	case "state":
		return "statuses", "s", fs, nil
	}
	return "", "", nil, fmt.Errorf("%w: relation %s", ErrNotCompilable, name)
}
