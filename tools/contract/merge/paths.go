package merge

import "reflect"

var methodOrder = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

type opRec struct {
	id, method, path, module string
	op                       map[string]any
}

type opSite struct{ method, path, file string }

// paths merges the paths of one fragment: a path and method in one file only (RULE-2), unique operationId, tags present (RULE-4).
func (m *merger) paths(f Fragment) {
	paths, _ := f.Doc["paths"].(map[string]any)
	for _, p := range sortedKeys(paths) {
		item, _ := m.refs.rewrite(paths[p], f.File, "/paths/"+p).(map[string]any)
		if m.items[p] == nil {
			m.items[p] = map[string]any{}
		}
		for _, k := range sortedKeys(item) {
			if isMethod(k) {
				m.operation(f, p, k, item[k])
			} else {
				m.pathKey(f, p, k, item[k])
			}
		}
	}
}

func (m *merger) pathKey(f Fragment, p, k string, v any) {
	if prev, ok := m.items[p][k]; ok && !reflect.DeepEqual(prev, v) {
		m.c.add(CodePathConflict, "%s %s in %s, %s", p, k, m.pathFile[p], f.File)
		return
	}
	m.items[p][k] = v
	if _, ok := m.pathFile[p]; !ok {
		m.pathFile[p] = f.File
	}
}

func (m *merger) operation(f Fragment, p, method string, v any) {
	key := p + " " + method
	if prev, dup := m.sites[key]; dup {
		m.c.add(CodePathConflict, "%s %s in %s, %s", p, method, prev.file, f.File)
		return
	}
	m.sites[key] = opSite{method, p, f.File}
	m.items[p][method] = v
	if _, ok := m.pathFile[p]; !ok {
		m.pathFile[p] = f.File
	}
	op, _ := v.(map[string]any)
	id, _ := op["operationId"].(string)
	switch {
	case id == "":
		m.c.add(CodeOperationIDMissing, "%s %s in %s", p, method, f.File)
	case m.ids[id] != "":
		m.c.add(CodeOperationIDDup, "%s in %s, %s", id, m.ids[id], f.File)
	default:
		m.ids[id] = f.File
		m.ops = append(m.ops, opRec{id, method, p, f.Module(), op})
	}
	if tags, _ := op["tags"].([]any); len(tags) == 0 {
		m.c.add(CodeTagsMissing, "%s %s in %s", p, method, f.File)
	}
}

func isMethod(k string) bool {
	for _, x := range methodOrder {
		if x == k {
			return true
		}
	}
	return false
}
