package merge

import (
	"reflect"
	"sort"
)

type origin struct {
	module string
	shared bool
}

// components merges the components of one fragment into the merged document (RULE-3). A shared component (from _base.yaml or
// common.yaml) may be repeated only when deep-equal; a module component may not reuse any name. Schemas of modules record their
// origin module in x-draqen-module.
func (m *merger) components(f Fragment) {
	comps, _ := f.Doc["components"].(map[string]any)
	for _, kind := range sortedKeys(comps) {
		items, _ := comps[kind].(map[string]any)
		for _, name := range sortedKeys(items) {
			comp := m.refs.rewrite(items[name], f.File, "/components/"+kind+"/"+name)
			m.component(f, kind, name, comp)
		}
	}
}

func (m *merger) component(f Fragment, kind, name string, comp any) {
	if m.comps[kind] == nil {
		m.comps[kind] = map[string]any{}
	}
	key := kind + "/" + name
	if prev, exists := m.origins[key]; exists {
		if !prev.shared {
			m.c.add(CodeComponentClash, "%s in %s, %s", key, prevFile(prev), f.File)
		} else if !reflect.DeepEqual(m.comps[kind][name], comp) {
			m.c.add(CodeComponentRedefined, "%s in %s, %s", key, prevFile(prev), f.File)
		}
		return
	}
	m.origins[key] = origin{module: f.Module(), shared: f.Shared()}
	if s, ok := comp.(map[string]any); ok && kind == "schemas" && !f.Shared() {
		if _, alias := s["$ref"]; !alias {
			s["x-draqen-module"] = f.Module()
		}
	}
	m.comps[kind][name] = comp
}

func prevFile(o origin) string { return o.module + ".yaml" }

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
