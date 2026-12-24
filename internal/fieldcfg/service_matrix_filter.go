package fieldcfg

import (
	"slices"

	"github.com/google/uuid"
)

func nameOf(d DefInfo) string {
	if n := d.NameI18n["en"]; n != "" {
		return n
	}
	return d.Key
}

// anchorSource returns the scope that set an attribute; map attributes report the most specific layer that set any key.
func anchorSource(src SourceMap, anchor string) (string, bool) {
	if s, ok := src[anchor]; ok {
		return s, true
	}
	order := []string{"workspace", "team", "type", "team+type"}
	best, found := -1, ""
	for k, v := range src {
		if len(k) > len(anchor) && k[:len(anchor)] == anchor && k[len(anchor)] == '.' {
			if i := slices.Index(order, v); i > best {
				best, found = i, v
			}
		}
	}
	return found, best >= 0
}

func ownSet(r *Row, anchor string) bool {
	switch anchor {
	case "is_visible":
		return r.IsVisible != nil
	case "required_mode":
		return r.RequiredMode != nil
	case "customer_visible":
		return r.CustomerVisible != nil
	case "customer_editable":
		return r.CustomerEditable != nil
	case "edit_mode":
		return r.EditMode != nil
	case "label_i18n":
		return len(r.LabelI18n) > 0
	case "help_i18n":
		return len(r.HelpI18n) > 0
	case "default_kind":
		return r.DefaultKind != nil
	case "group_key":
		return r.GroupKey != nil || r.SortKey != nil
	}
	return len(r.Placement) > 0
}

// ScopeScopeName maps a source-map scope to the contract enum of Cell.source.
func ScopeScopeName(s string) string {
	switch s {
	case "type":
		return "issue_type"
	case "team+type":
		return "team_type"
	}
	return s
}

// ChangedCells counts the cells (rows) the draft changes against live.
func ChangedCells(live, draft Doc) int {
	p := Diff(rowsOf(live), draft, func() uuid.UUID { return uuid.Nil })
	return len(p.Insert) + len(p.Update) + len(p.Delete)
}

func rowsOf(d Doc) []LiveRow {
	out := make([]LiveRow, 0, len(d.FieldConfigs))
	for _, r := range d.FieldConfigs {
		out = append(out, LiveRow{ID: uuid.Nil, Version: 1, Row: r})
	}
	return out
}

func filterRows(rows []MatrixRow, group, q string) []MatrixRow {
	if group == "" && q == "" {
		return rows
	}
	out := rows[:0:0]
	for _, r := range rows {
		if group != "" && r.GroupKey != group {
			continue
		}
		if q != "" && !containsFold(r.Name, q) && !containsFold(r.Field, q) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func containsFold(s, sub string) bool {
	return len(sub) <= len(s) && indexFold(s, sub) >= 0
}

func indexFold(s, sub string) int {
	ls, lsub := []rune(s), []rune(sub)
	for i := 0; i+len(lsub) <= len(ls); i++ {
		ok := true
		for j := range lsub {
			if lower(ls[i+j]) != lower(lsub[j]) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func lower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}
