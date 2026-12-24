package fieldcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// Limits of one draft document (F06 5.4: 200 fields x 40 layer rows); a patch is at most MaxCells cells.
const (
	MaxRows  = 8000
	MaxCells = 500
	DocV     = 1
)

// Doc is the draft and snapshot document of the config domain "fields" (data-model 5.4): the field_configs rows keyed by (field, team, type).
// Definitions and options are not part of it (D-F06-2). Backfills is always empty at launch (the trim list removed the strategies).
type Doc struct {
	V            int               `json:"v"`
	FieldConfigs []Row             `json:"field_configs"`
	Backfills    []json.RawMessage `json:"backfills"`
}

// RowKey is the identity of a row inside a document.
func RowKey(r *Row) string {
	k := r.Field + "|-|-"
	if r.Team != nil || r.IssueType != nil {
		k = r.Field + "|" + idOrDash(r.Team) + "|" + idOrDash(r.IssueType)
	}
	return k
}

func idOrDash(id *uuid.UUID) string {
	if id == nil {
		return "-"
	}
	return id.String()
}

// DecodeDoc reads a stored or submitted document strictly: unknown keys, a version other than 1, duplicate rows and backfills are refused.
func DecodeDoc(raw []byte) (Doc, error) {
	var d Doc
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return Doc{}, fmt.Errorf("fieldcfg: decode document: %w", err)
	}
	if d.V != DocV || len(d.Backfills) > 0 {
		return Doc{}, fmt.Errorf("fieldcfg: unsupported document (v=%d, backfills=%d)", d.V, len(d.Backfills))
	}
	seen := map[string]bool{}
	for i := range d.FieldConfigs {
		k := RowKey(&d.FieldConfigs[i])
		if seen[k] {
			return Doc{}, fmt.Errorf("fieldcfg: duplicate row %s", k)
		}
		seen[k] = true
	}
	return d, nil
}

// EncodeDoc is deterministic: rows are sorted by key, empty rows are dropped.
func EncodeDoc(d Doc) ([]byte, error) {
	rows := make([]Row, 0, len(d.FieldConfigs))
	for i := range d.FieldConfigs {
		if !IsEmptyRow(&d.FieldConfigs[i]) {
			rows = append(rows, d.FieldConfigs[i])
		}
	}
	slices.SortFunc(rows, func(a, b Row) int { return cmpStr(RowKey(&a), RowKey(&b)) })
	return json.Marshal(Doc{V: DocV, FieldConfigs: rows, Backfills: []json.RawMessage{}})
}

// IsEmptyRow: every attribute inherits, so the row is dropped at publish (F06 8.7).
func IsEmptyRow(r *Row) bool {
	return r.IsVisible == nil && r.RequiredMode == nil && len(r.RequiredStatusIDs) == 0 && len(r.RequiredStatusCategories) == 0 &&
		r.CustomerVisible == nil && r.CustomerEditable == nil && r.EditMode == nil && r.EditableBy == nil && len(r.LabelI18n) == 0 &&
		len(r.HelpI18n) == 0 && r.DefaultKind == nil && len(r.DefaultValue) == 0 && r.GroupKey == nil && r.SortKey == nil && len(r.Placement) == 0
}

// ScopeRef is the scope of one matrix view or cells patch (workspace, team, issue_type, team_type).
type ScopeRef struct {
	Scope     string     `json:"scope"`
	Team      *uuid.UUID `json:"team_id,omitempty"`
	IssueType *uuid.UUID `json:"issue_type_id,omitempty"`
}

// Check enforces which ids a scope names: none for workspace, a team for team, a type for issue_type, both for team_type. Anything else is
// refused, so a patch can never write to a layer the caller did not name.
func (s ScopeRef) Check() error {
	wantT, wantY := false, false
	switch s.Scope {
	case "workspace":
	case "team":
		wantT = true
	case "issue_type":
		wantY = true
	case "team_type":
		wantT, wantY = true, true
	default:
		return invalidAt("/scope/scope", "invalid_enum", "Use workspace, team, issue_type or team_type.")
	}
	if (s.Team != nil) != wantT || (s.IssueType != nil) != wantY {
		return invalidAt("/scope", "invalid", "The ids must match the scope.")
	}
	if (s.Team != nil && *s.Team == uuid.Nil) || (s.IssueType != nil && *s.IssueType == uuid.Nil) {
		return invalidAt("/scope", "invalid_uuid", "Not a valid id.")
	}
	return nil
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
