package fieldcfg

import (
	"strconv"

	"github.com/google/uuid"
)

// CellPatch is one entry of a CellsPatch (contract CellsPatch.cells): set attributes, unset attributes (a unit name unsets the whole unit), or
// reset the row of the scope (delete it, every attribute inherits).
type CellPatch struct {
	Field string         `json:"field"`
	Set   map[string]any `json:"set"`
	Unset []string       `json:"unset"`
	Reset bool           `json:"reset"`
}

// CellEnv is what the cell checks need from the workspace: the custom fields (by key) and, for archived ones, the flag.
type CellEnv struct {
	Custom map[string]CustomDef
}

// ApplyCells applies the patch of one scope to a document and returns the new document; the input is not modified. Every error is a 422 with
// the path /cells/<i>/..., nothing is applied on error. Only rows of the scope named by the caller are touched (Team and IssueType come from
// the scope, never from the cell).
func ApplyCells(doc Doc, sc ScopeRef, cells []CellPatch, env CellEnv) (Doc, error) {
	if err := sc.Check(); err != nil {
		return Doc{}, err
	}
	if len(cells) == 0 || len(cells) > MaxCells {
		return Doc{}, invalidAt("/cells", "too_many_items", "1 to "+strconv.Itoa(MaxCells)+" cells.")
	}
	rows := make(map[string]Row, len(doc.FieldConfigs)+len(cells))
	for _, r := range doc.FieldConfigs {
		rows[RowKey(&r)] = r
	}
	seen := map[string]bool{}
	for i, c := range cells {
		p := "/cells/" + strconv.Itoa(i)
		kind, err := checkField(p, c.Field, env)
		if err != nil {
			return Doc{}, err
		}
		if seen[c.Field] {
			return Doc{}, invalidAt(p+"/field", "duplicate", "A field appears once per patch.")
		}
		seen[c.Field] = true
		k := RowKey(&Row{Field: c.Field, Team: sc.Team, IssueType: sc.IssueType})
		if c.Reset {
			if len(c.Set) > 0 || len(c.Unset) > 0 {
				return Doc{}, invalidAt(p, "invalid", "reset excludes set and unset.")
			}
			delete(rows, k)
			continue
		}
		if len(c.Set) == 0 && len(c.Unset) == 0 {
			return Doc{}, invalidAt(p, "required", "set, unset or reset.")
		}
		row, ok := rows[k]
		if !ok {
			row = Row{Field: c.Field, Team: cloneID(sc.Team), IssueType: cloneID(sc.IssueType)}
		}
		if err = unsetAttrs(p, &row, c.Unset); err != nil {
			return Doc{}, err
		}
		if err = setAttrs(p, &row, c.Set, kind); err != nil {
			return Doc{}, err
		}
		if IsEmptyRow(&row) {
			delete(rows, k)
		} else {
			rows[k] = row
		}
	}
	if len(rows) > MaxRows {
		return Doc{}, invalidAt("/cells", "too_many_items", "The draft holds too many rows.")
	}
	out := Doc{V: DocV, FieldConfigs: make([]Row, 0, len(rows)), Backfills: doc.Backfills}
	for _, r := range rows {
		out.FieldConfigs = append(out.FieldConfigs, r)
	}
	return out, nil
}

func cloneID(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := *id
	return &v
}

// checkField resolves the reference: a built-in of the registry or a live custom field; an archived field takes no new cells (RULE-45).
func checkField(p, ref string, env CellEnv) (string, error) {
	if len(ref) > 8 && ref[:8] == "builtin:" {
		for i := range registry {
			if registry[i].Key == ref[8:] {
				return KindBuiltin, nil
			}
		}
		return "", invalidAt(p+"/field", "unknown_reference", "Unknown built-in field.")
	}
	if len(ref) > 7 && ref[:7] == "custom:" {
		d, ok := env.Custom[ref[7:]]
		switch {
		case !ok:
			return "", invalidAt(p+"/field", "unknown_reference", "Unknown custom field.")
		case d.Archived:
			return "", invalidAt(p+"/field", "invalid", "The field is archived.")
		}
		return KindCustom, nil
	}
	return "", invalidAt(p+"/field", "invalid", "Use builtin:<key> or custom:<key>.")
}
