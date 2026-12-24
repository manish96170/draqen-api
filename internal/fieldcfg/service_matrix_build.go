package fieldcfg

import (
	"github.com/google/uuid"
)

// Attributes of a matrix row (contract MatrixRow.cells) and the source-map anchors that feed each.
var cellAttrs = []struct{ Name, Anchor string }{
	{"is_visible", "is_visible"}, {"required", "required_mode"}, {"customer_visible", "customer_visible"}, {"customer_editable", "customer_editable"},
	{"edit", "edit_mode"}, {"label", "label_i18n"}, {"help", "help_i18n"}, {"default", "default_kind"}, {"group", "group_key"}, {"placement", "placement"},
}

// Cell is one attribute of one field at the selected scope: the folded value, the layer that set it, whether the row of the scope sets it itself
// and whether the draft changes it against the live rows.
type Cell struct {
	Value  any    `json:"value"`
	Source string `json:"source"`
	Own    bool   `json:"own"`
	Dirty  bool   `json:"dirty"`
}

// MatrixRow is one field of the matrix.
type MatrixRow struct {
	Field    string          `json:"field"`
	Kind     string          `json:"kind"`
	Type     string          `json:"type"`
	Name     string          `json:"name"`
	Archived bool            `json:"archived"`
	GroupKey string          `json:"group_key,omitempty"`
	Flags    map[string]bool `json:"flags"`
	Cells    map[string]Cell `json:"cells"`
}

// Matrix is the answer of getFieldConfigMatrix.
type Matrix struct {
	Scope       ScopeRef    `json:"scope"`
	Draft       *DraftRef   `json:"draft"`
	FieldsEpoch int64       `json:"fields_epoch"`
	Rows        []MatrixRow `json:"rows"`
}

// DraftRef is the draft summary of a matrix answer.
type DraftRef struct {
	ID           uuid.UUID `json:"id"`
	Version      int       `json:"version"`
	ChangedCells int       `json:"changed_cells"`
}

// applies reports whether a row takes part in the fold of the scope: its layer is the scope or below it.
func applies(r *Row, sc ScopeRef) bool {
	return (r.Team == nil || (sc.Team != nil && *r.Team == *sc.Team)) && (r.IssueType == nil || (sc.IssueType != nil && *r.IssueType == *sc.IssueType))
}

func exact(r *Row, sc ScopeRef) bool {
	return same(r.Team, sc.Team) && same(r.IssueType, sc.IssueType)
}

func same(a, b *uuid.UUID) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func foldAt(base FieldDefault, b *Builtin, doc Doc, field string, sc ScopeRef) (Resolved, SourceMap, *Row) {
	var rows []Row
	var own *Row
	for i := range doc.FieldConfigs {
		r := &doc.FieldConfigs[i]
		if r.Field != field || !applies(r, sc) {
			continue
		}
		rows = append(rows, *r)
		if exact(r, sc) {
			own = r
		}
	}
	res, src := Fold(base, rows)
	if b != nil {
		res = Clamp(res, *b)
	}
	return res, src, own
}

func valueOf(r Resolved, name string) any {
	switch name {
	case "is_visible":
		return r.IsVisible
	case "required":
		return map[string]any{"mode": r.RequiredMode, "status_ids": r.RequiredStatusIDs, "status_categories": r.RequiredStatusCategories}
	case "customer_visible":
		return r.CustomerVisible
	case "customer_editable":
		return r.CustomerEditable
	case "edit":
		return map[string]any{"mode": r.EditMode, "editable_by": r.EditableBy}
	case "label":
		return r.LabelI18n
	case "help":
		return r.HelpI18n
	case "default":
		return map[string]any{"kind": r.DefaultKind, "value": r.DefaultValue}
	case "group":
		return map[string]any{"group_key": r.GroupKey, "sort_key": r.SortKey}
	}
	return r.Placement
}

// BuildMatrix folds every field for one scope. live is the stored document, draft the open draft document (nil when none): with a draft the
// values are the draft's and Dirty marks the cells that differ from live. Archived custom fields are listed (RULE-45) and flagged.
func BuildMatrix(live Doc, draft *Doc, defs []DefInfo, sc ScopeRef) []MatrixRow {
	cur := live
	if draft != nil {
		cur = *draft
	}
	var out []MatrixRow
	add := func(base FieldDefault, b *Builtin, kind, typ, name string, archived bool) {
		res, src, own := foldAt(base, b, cur, base.Field, sc)
		lres, _, _ := foldAt(base, b, live, base.Field, sc)
		row := MatrixRow{Field: base.Field, Kind: kind, Type: typ, Name: name, Archived: archived, Cells: map[string]Cell{},
			Flags: map[string]bool{"fixed_required": b != nil && b.Fixed, "can_hide": b == nil || (b.Hide && !b.Fixed), "customer_capable": b == nil || b.Cust}}
		if base.GroupKey != nil {
			row.GroupKey = *base.GroupKey
		}
		for _, a := range cellAttrs {
			c := Cell{Value: valueOf(res, a.Name), Source: "default", Dirty: draft != nil && !jsonEq(valueOf(res, a.Name), valueOf(lres, a.Name))}
			if s, ok := anchorSource(src, a.Anchor); ok {
				c.Source = ScopeScopeName(s)
			}
			c.Own = own != nil && ownSet(own, a.Anchor)
			row.Cells[a.Name] = c
		}
		out = append(out, row)
	}
	for i := range registry {
		b := registry[i]
		add(BuiltinDefault(i), &b, KindBuiltin, b.Type, b.Key, false)
	}
	for _, d := range defs {
		kind := KindCustom
		if d.IsRole {
			kind = "role"
		}
		f := CustomDefault(d.Key, d.Type)
		f.Archived = d.Archived
		add(f, nil, kind, d.Type, nameOf(d), d.Archived)
	}
	return out
}
