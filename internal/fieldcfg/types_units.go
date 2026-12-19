package fieldcfg

import (
	"maps"
	"slices"

	"github.com/google/uuid"
)

// units are the attribute groups set together (RULE-43, F06 8.6). The first attribute is the anchor: a row sets the unit when the anchor is
// not NULL, and the source map records the anchor. The group unit is the exception: either attribute sets it and the other keeps the previous value.
var units = [][]string{
	{"is_visible"},
	{"required_mode", "required_status_ids", "required_status_categories"},
	{"customer_visible"},
	{"customer_editable"},
	{"edit_mode", "editable_by"},
	{"default_kind", "default_value"},
	{"group_key", "sort_key"},
}

// mergedMaps are the attributes merged per key instead of replaced.
var mergedMaps = []string{"label_i18n", "help_i18n", "placement"}

func (r Resolved) clone() Resolved {
	r.RequiredStatusIDs = slices.Clone(r.RequiredStatusIDs)
	if r.RequiredStatusIDs == nil {
		r.RequiredStatusIDs = []uuid.UUID{}
	}
	r.RequiredStatusCategories = slices.Clone(r.RequiredStatusCategories)
	if r.RequiredStatusCategories == nil {
		r.RequiredStatusCategories = []string{}
	}
	if r.EditableBy != nil {
		c := cloneEditable(*r.EditableBy)
		r.EditableBy = &c
	}
	r.LabelI18n = nonNil(maps.Clone(r.LabelI18n))
	r.HelpI18n = nonNil(maps.Clone(r.HelpI18n))
	r.Placement = nonNil(maps.Clone(r.Placement))
	r.DefaultValue = slices.Clone(r.DefaultValue)
	r.GroupKey, r.SortKey = cloneStr(r.GroupKey), cloneStr(r.SortKey)
	return r
}

func nonNil[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

func cloneStr(p *string) *string {
	if p == nil {
		return nil
	}
	s := *p
	return &s
}

func cloneEditable(e EditableBy) EditableBy {
	e.RoleIDs = nonNilSlice(slices.Clone(e.RoleIDs))
	e.GroupIDs = nonNilSlice(slices.Clone(e.GroupIDs))
	return e
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Units returns a copy of the attribute units.
func Units() [][]string {
	out := make([][]string, len(units))
	for i, u := range units {
		out[i] = slices.Clone(u)
	}
	return out
}

// MergedMaps returns a copy of the per-key merged attributes.
func MergedMaps() []string { return slices.Clone(mergedMaps) }
