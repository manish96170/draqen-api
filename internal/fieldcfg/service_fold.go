package fieldcfg

import (
	"maps"
	"slices"
)

// Fold applies the rows of one field over its code default, ascending by level (workspace, team, type, team+type; later wins). A NULL attribute
// inherits; the unit anchors in Units() decide which rows set a unit (RULE-43). Rows are stably sorted by level here, so the order of the input
// does not matter, and neither base nor rows are modified. The result and the source map are what the TypeScript twin must reproduce exactly.
func Fold(base FieldDefault, rows []Row) (Resolved, SourceMap) {
	r := base.clone()
	src := SourceMap{}
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b Row) int { return a.Level() - b.Level() })
	for i := range sorted {
		foldRow(&r, src, &sorted[i])
	}
	return r, src
}

func foldRow(r *Resolved, src SourceMap, row *Row) {
	scope := row.Scope()
	if row.IsVisible != nil {
		r.IsVisible, src["is_visible"] = *row.IsVisible, scope
	}
	if row.RequiredMode != nil {
		r.RequiredMode, src["required_mode"] = *row.RequiredMode, scope
		r.RequiredStatusIDs = nonNilSlice(slices.Clone(row.RequiredStatusIDs))
		r.RequiredStatusCategories = nonNilSlice(slices.Clone(row.RequiredStatusCategories))
	}
	if row.CustomerVisible != nil {
		r.CustomerVisible, src["customer_visible"] = *row.CustomerVisible, scope
	}
	if row.CustomerEditable != nil {
		r.CustomerEditable, src["customer_editable"] = *row.CustomerEditable, scope
	}
	foldEdit(r, src, row, scope)
	foldDefault(r, src, row, scope)
	foldGroup(r, src, row, scope)
	foldMaps(r, src, row, scope)
}

func foldEdit(r *Resolved, src SourceMap, row *Row, scope string) {
	if row.EditMode == nil {
		return
	}
	r.EditMode, src["edit_mode"] = *row.EditMode, scope
	r.EditableBy = nil
	if row.EditableBy != nil {
		e := cloneEditable(*row.EditableBy)
		r.EditableBy = &e
	}
}

// foldDefault: kind none clears an inherited default and its value; only static keeps a value.
func foldDefault(r *Resolved, src SourceMap, row *Row, scope string) {
	if row.DefaultKind == nil {
		return
	}
	r.DefaultKind, src["default_kind"] = *row.DefaultKind, scope
	r.DefaultValue = nil
	if *row.DefaultKind == DefaultStatic {
		r.DefaultValue = slices.Clone(row.DefaultValue)
	}
}

// foldGroup: group_key and sort_key are one unit, set when either is non-NULL; the other keeps its previous value.
func foldGroup(r *Resolved, src SourceMap, row *Row, scope string) {
	if row.GroupKey == nil && row.SortKey == nil {
		return
	}
	src["group_key"] = scope
	if row.GroupKey != nil {
		r.GroupKey = cloneStr(row.GroupKey)
	}
	if row.SortKey != nil {
		r.SortKey = cloneStr(row.SortKey)
	}
}

func foldMaps(r *Resolved, src SourceMap, row *Row, scope string) {
	for lang, v := range row.LabelI18n {
		r.LabelI18n[lang], src["label_i18n."+lang] = v, scope
	}
	for lang, v := range row.HelpI18n {
		r.HelpI18n[lang], src["help_i18n."+lang] = v, scope
	}
	for k, v := range row.Placement {
		r.Placement[k], src["placement."+k] = v, scope
	}
}

// MergeSources overlays later onto earlier (what folding the later rows after the earlier ones records).
func MergeSources(earlier, later SourceMap) SourceMap {
	out := maps.Clone(earlier)
	if out == nil {
		out = SourceMap{}
	}
	maps.Copy(out, later)
	return out
}
