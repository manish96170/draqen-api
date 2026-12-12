package filter

var comparatorOps = map[string]bool{
	"eq": true, "neq": true, "in": true, "nin": true, "null": true, "lt": true, "lte": true, "gt": true, "gte": true,
	"eqIgnoreCase": true, "neqIgnoreCase": true, "startsWith": true, "notStartsWith": true, "endsWith": true, "notEndsWith": true,
	"contains": true, "notContains": true, "containsIgnoreCase": true, "notContainsIgnoreCase": true,
}

var quantifiers = map[string]bool{"some": true, "every": true, "none": true}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// resolve finds the registry entry of key k, or a synthesized one for a custom field, and applies the viewer rules: unknown key,
// customer filterable subset, required atom, custom field visibility. A forbidden field is reported like F07 4.6 and RULE-9 say.
func (w *walker) resolve(sc scope, k, p string) (Field, bool) {
	if ck, ok := customKey(k); ok && sc.custom {
		return w.custom(ck, k, p)
	}
	fd, ok := find(sc.fields, k)
	if !ok {
		w.add(p, CodeUnknownField, "unknown field %q", k)
		return Field{}, false
	}
	if w.ctx.restricted() && !fd.CustomerFilterable {
		w.add(p, CodeFieldForbidden, "field %q is not available", k)
		return Field{}, false
	}
	if fd.RequiresAtom != nil && !w.ctx.holds(*fd.RequiresAtom) {
		w.add(p, CodeFieldForbidden, "field %q is not available", k)
		return Field{}, false
	}
	return fd, true
}

func (w *walker) custom(ck, k, p string) (Field, bool) {
	var def CustomDef
	var ok bool
	if w.ctx.Custom != nil {
		def, ok = w.ctx.Custom.Lookup(ck)
	}
	if !ok || def.Archived {
		w.add(p, CodeUnknownField, "unknown field %q", k)
		return Field{}, false
	}
	if !def.Viewable || w.ctx.restricted() {
		w.add(p, CodeFieldForbidden, "field %q is not available", k)
		return Field{}, false
	}
	f, ok := customField(k, def.Type)
	if !ok {
		w.add(p, CodeUnknownField, "unknown field %q", k)
	}
	return f, ok
}

// customField maps a custom field type to a comparator family (F07 4.5). multiselect and multiuser mean "contains" for eq and in; every
// is not allowed.
func customField(key, typ string) (Field, bool) {
	var f Field
	switch typ {
	case "text", "url":
		f = mk(key, TString, "one", opsStr)
	case "number":
		f = mk(key, TNumber, "one", opsNum)
	case "date":
		f = mk(key, TDate, "one", opsNum)
	case "checkbox":
		f = mk(key, TBool, "one", opsBool)
	case "select", "user", "issue_ref":
		f = mk(key, TID, "one", opsID)
	case "multiselect", "multiuser":
		f = mk(key, TID, "many", []string{"eq", "in", "null"})
	default:
		return Field{}, false
	}
	f.Custom = true
	return f, true
}
