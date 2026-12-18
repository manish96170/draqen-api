package filter

import (
	"sort"
	"strings"
)

// qscope is the registry a query is parsed against: an entity registry or the sub registry of a relation. viewer is nil for the
// client-parity parse (no viewer rules); defs resolves custom fields.
type qscope struct {
	fields []Field
	custom bool
	viewer *Ctx
	defs   CustomFields
}

// lookup status.
const (
	lkFound = iota
	lkUnknown
	lkForbidden
)

var customAliases = []string{CustomPrefix, "cf."}

// lookup finds a field by key or alias, case-insensitively, and applies the viewer rules of Validate (F07 4.6, RULE-9).
func (s qscope) lookup(name string) (Field, int) {
	l := strings.ToLower(name)
	for _, pre := range customAliases {
		if rest, ok := strings.CutPrefix(l, pre); ok && s.custom {
			return s.customField(rest)
		}
	}
	for pass := 0; pass < 2; pass++ {
		for _, f := range s.fields {
			if pass == 0 && f.Key == l || pass == 1 && has(f.Aliases, l) {
				return f, s.allowed(f)
			}
		}
	}
	return Field{}, lkUnknown
}

func (s qscope) allowed(f Field) int {
	if s.viewer != nil && (s.viewer.restricted() && !f.CustomerFilterable || f.RequiresAtom != nil && !s.viewer.holds(*f.RequiresAtom)) {
		return lkForbidden
	}
	return lkFound
}

func (s qscope) customField(key string) (Field, int) {
	if key == "" || s.defs == nil {
		return Field{}, lkUnknown
	}
	def, ok := s.defs.Lookup(key)
	if !ok || def.Archived {
		return Field{}, lkUnknown
	}
	f, ok := customField(CustomPrefix+key, def.Type)
	if !ok {
		return Field{}, lkUnknown
	}
	if !def.Viewable || s.viewer != nil && s.viewer.restricted() {
		return f, lkForbidden
	}
	return f, lkFound
}

// names lists every key and alias the viewer could use, sorted, for did-you-mean suggestions.
func (s qscope) names() []string {
	var out []string
	for _, f := range s.fields {
		if s.allowed(f) != lkFound {
			continue
		}
		out = append(out, f.Key)
		out = append(out, f.Aliases...)
	}
	sort.Strings(out)
	return out
}

func entityScope(e Entity, o ParseOpts) qscope {
	defs := o.Custom
	if defs == nil && o.Viewer != nil {
		defs = o.Viewer.Custom
	}
	return qscope{fields: Registry(e), custom: SupportsCustom(e), viewer: o.Viewer, defs: defs}
}

func (s qscope) nested(name string) (qscope, bool) {
	fs, ok := NestedFields(name)
	if !ok || name == "" {
		return qscope{}, false
	}
	return qscope{fields: fs, custom: Entity(name).Valid() && SupportsCustom(Entity(name)), viewer: s.viewer, defs: s.defs}, true
}
