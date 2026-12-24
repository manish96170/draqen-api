package fieldcfg

import (
	"encoding/json"
	"strconv"

	"github.com/google/uuid"
)

// Validation codes of the fields domain (data-model 3.32, approved table B88). The i18n key of each is errors.<code>.message.
const (
	CodeRequiredWithoutDefault = "fields.required_without_default_on_create"
	CodeHiddenButRequired      = "fields.hidden_but_required"
	CodeCustomerNotVisible     = "fields.customer_editable_not_visible"
	CodeStatusUnknown          = "fields.status_unknown"
	CodeOptionArchivedDefault  = "fields.option_archived_default"
	CodeLimitExceeded          = "fields.limit_exceeded"
	CodeRequiredBackfill       = "fields.required_backfill"
	CodeRoleFieldNotUser       = "fields.role_field_not_user_type"
)

// Issue is one validation item; Path is a JSON pointer into the document.
type Issue struct {
	Code   string         `json:"code"`
	Path   string         `json:"path"`
	Params map[string]any `json:"params,omitempty"`
}

// Resolution asks the editor for a decision; at launch only the violation count of a field made required (RULE-47, trimmed to a warning).
type Resolution struct {
	Code    string   `json:"code"`
	Field   string   `json:"field"`
	Options []string `json:"options"`
	Count   int      `json:"violating_issues"`
	Capped  bool     `json:"estimated"`
}

// Report is the result of Validate. Errors block publish, warnings do not.
type Report struct {
	Errors      []Issue
	Warnings    []Issue
	Resolutions []Resolution
}

// OK is true when nothing blocks the publish.
func (r Report) OK() bool { return len(r.Errors) == 0 }

// FieldFact is what validation knows about one field of the workspace.
type FieldFact struct {
	Kind       string // builtin or custom
	Type       string
	ID         uuid.UUID // custom only
	Archived   bool
	IsRole     bool
	TypeConfig json.RawMessage
}

// Facts are the rows validation needs besides the document. A missing fact is an error of the caller, never an empty answer.
type Facts struct {
	Fields   map[string]FieldFact
	Statuses map[uuid.UUID]bool
	Teams    map[uuid.UUID]bool
	Types    map[uuid.UUID]bool
	Roles    map[uuid.UUID]bool
	Groups   map[uuid.UUID]bool
	// CheckDefault validates a static default against the field type_config (fields.CheckValue); it returns the approved code of the failure ("" = ok).
	CheckDefault func(field string, raw json.RawMessage) (code string, err error)
	// DefaultOptionState reports whether the option named by a select default exists and is archived.
	DefaultOptionState func(field string, option uuid.UUID) (exists, archived bool, err error)
}

// Validate checks a document. It is pure over its inputs; the caller supplies facts read in the transaction.
func Validate(doc Doc, f Facts) (Report, error) {
	var rep Report
	if len(doc.FieldConfigs) > MaxRows {
		rep.Errors = append(rep.Errors, Issue{Code: CodeLimitExceeded, Path: "/field_configs", Params: map[string]any{"max": MaxRows}})
	}
	for i := range doc.FieldConfigs {
		r := &doc.FieldConfigs[i]
		p := "/field_configs/" + strconv.Itoa(i)
		fact, ok := f.Fields[r.Field]
		if !ok || fact.Archived {
			rep.Errors = append(rep.Errors, Issue{Code: "invalid", Path: p + "/field"})
			continue
		}
		scopeFacts(&rep, r, p, f)
		builtinRules(&rep, r, p, fact)
		if err := rowRules(&rep, doc, r, p, fact, f); err != nil {
			return Report{}, err
		}
	}
	return rep, nil
}

func scopeFacts(rep *Report, r *Row, p string, f Facts) {
	if r.Team != nil && !f.Teams[*r.Team] {
		rep.Errors = append(rep.Errors, Issue{Code: "unknown_reference", Path: p + "/team"})
	}
	if r.IssueType != nil && !f.Types[*r.IssueType] {
		rep.Errors = append(rep.Errors, Issue{Code: "unknown_reference", Path: p + "/issue_type"})
	}
	for j, id := range r.RequiredStatusIDs {
		if !f.Statuses[id] {
			rep.Errors = append(rep.Errors, Issue{Code: CodeStatusUnknown, Path: p + "/required_status_ids/" + strconv.Itoa(j), Params: map[string]any{"status_id": id}})
		}
	}
	if r.EditableBy != nil {
		for _, id := range r.EditableBy.RoleIDs {
			if !f.Roles[id] {
				rep.Errors = append(rep.Errors, Issue{Code: "unknown_reference", Path: p + "/editable_by/role_ids"})
			}
		}
		for _, id := range r.EditableBy.GroupIDs {
			if !f.Groups[id] {
				rep.Errors = append(rep.Errors, Issue{Code: "unknown_reference", Path: p + "/editable_by/group_ids"})
			}
		}
	}
}
