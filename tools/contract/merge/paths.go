package merge

import "reflect"

var methodOrder = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// Kinds of operation records.
const (
	KindPath    = "path"
	KindWebhook = "webhook"
)

type opRec struct {
	id, method, path, module, kind string
	op                             map[string]any
	shared                         any // path-level parameters of the (resolved) path item
}

type opSite struct{ method, path, file string }

// section is the merged state of one path-item map: the root paths or the root webhooks.
type section struct {
	kind  string
	items map[string]map[string]any
	files map[string]string
	sites map[string]opSite
}

func newSection(kind string) *section {
	return &section{kind: kind, items: map[string]map[string]any{}, files: map[string]string{}, sites: map[string]opSite{}}
}

func (s *section) label(name string) string {
	if s.kind == KindWebhook {
		return "webhook " + name
	}
	return name
}

// paths merges the paths and webhooks of one fragment: a name and method in one file only (RULE-2), unique operationId, tags
// present (RULE-4).
func (m *merger) paths(f Fragment) {
	for _, s := range []*section{m.pathSec, m.hookSec} {
		key := "paths"
		if s.kind == KindWebhook {
			key = "webhooks"
		}
		items, _ := f.Doc[key].(map[string]any)
		for _, p := range sortedKeys(items) {
			item, _ := m.refs.rewrite(items[p], f.File, "/"+key+"/"+p).(map[string]any)
			if s.items[p] == nil {
				s.items[p] = map[string]any{}
			}
			for _, k := range sortedKeys(item) {
				if isMethod(k) {
					m.operation(s, f, p, k, item[k], item["parameters"])
				} else {
					m.pathKey(s, f, p, k, item[k])
				}
			}
			if raw, _ := items[p].(map[string]any); raw["$ref"] != nil {
				m.indexRef(s, f, p, raw)
			}
			if _, isRef := s.items[p]["$ref"]; isRef && m.hasInline(s, p) {
				m.c.add(CodePathConflict, "%s $ref and operations in %s, %s", s.label(p), s.files[p], f.File)
			}
		}
	}
}

func (m *merger) pathKey(s *section, f Fragment, p, k string, v any) {
	if prev, ok := s.items[p][k]; ok && !reflect.DeepEqual(prev, v) {
		m.c.add(CodePathConflict, "%s %s in %s, %s", s.label(p), k, s.files[p], f.File)
		return
	}
	s.items[p][k] = v
	if _, ok := s.files[p]; !ok {
		s.files[p] = f.File
	}
}

func (m *merger) operation(s *section, f Fragment, p, method string, v, shared any) {
	if m.index(s, f, p, method, v, shared) {
		s.items[p][method] = v
	}
}

// hasInline reports whether path p has an operation written in the path item itself (not through a $ref).
func (m *merger) hasInline(s *section, p string) bool {
	for _, k := range methodOrder {
		if _, ok := s.items[p][k]; ok {
			return true
		}
	}
	return false
}

// index records one operation (conflict, operationId and tag checks) and reports whether it was new.
func (m *merger) index(s *section, f Fragment, p, method string, v, shared any) bool {
	if prev, dup := s.sites[p+" "+method]; dup {
		m.c.add(CodePathConflict, "%s %s in %s, %s", s.label(p), method, prev.file, f.File)
		return false
	}
	s.sites[p+" "+method] = opSite{method, p, f.File}
	if _, ok := s.files[p]; !ok {
		s.files[p] = f.File
	}
	op, _ := v.(map[string]any)
	id, _ := op["operationId"].(string)
	switch {
	case id == "":
		m.c.add(CodeOperationIDMissing, "%s %s in %s", s.label(p), method, f.File)
	case m.ids[id] != "":
		m.c.add(CodeOperationIDDup, "%s in %s, %s", id, m.ids[id], f.File)
	default:
		m.ids[id] = f.File
		m.ops = append(m.ops, opRec{id, method, p, f.Module(), s.kind, op, shared})
	}
	if tags, _ := op["tags"].([]any); len(tags) == 0 {
		m.c.add(CodeTagsMissing, "%s %s in %s", s.label(p), method, f.File)
	}
	return true
}

func isMethod(k string) bool {
	for _, x := range methodOrder {
		if x == k {
			return true
		}
	}
	return false
}
