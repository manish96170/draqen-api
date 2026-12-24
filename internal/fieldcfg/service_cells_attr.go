package fieldcfg

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
)

const (
	maxLangs    = 50
	maxText     = 500
	maxDefault  = 4096
	maxStatuses = 100
	maxSubjects = 100
)

var (
	categories = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled"}
	groupKeys  = []string{"people", "classification", "planning", "effort_dates", "versions_env", "custom", "customer"}
	placements = []string{"create_form", "issue_sidebar", "list_default_column", "board_card"}
)

// unsetAttrs clears attributes. A unit name clears the unit (required, edit, default, group).
func unsetAttrs(p string, r *Row, names []string) error {
	for i, n := range names {
		switch n {
		case "is_visible":
			r.IsVisible = nil
		case "required", "required_mode":
			r.RequiredMode, r.RequiredStatusIDs, r.RequiredStatusCategories = nil, nil, nil
		case "customer_visible":
			r.CustomerVisible = nil
		case "customer_editable":
			r.CustomerEditable = nil
		case "edit", "edit_mode":
			r.EditMode, r.EditableBy = nil, nil
		case "label_i18n":
			r.LabelI18n = nil
		case "help_i18n":
			r.HelpI18n = nil
		case "default", "default_kind":
			r.DefaultKind, r.DefaultValue = nil, nil
		case "group", "group_key", "sort_key":
			r.GroupKey, r.SortKey = nil, nil
		case "placement":
			r.Placement = nil
		default:
			return invalidAt(p+"/unset/"+itoa(i), "invalid_enum", "Unknown attribute.")
		}
	}
	return nil
}

func setAttrs(p string, r *Row, set map[string]any, kind string) error {
	if len(set) > 24 {
		return invalidAt(p+"/set", "too_many_items", "Too many attributes.")
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	rawAll := map[string]json.RawMessage{}
	for _, k := range keys {
		b, err := json.Marshal(set[k])
		if err != nil {
			return invalidAt(p+"/set/"+k, "invalid", "Not a JSON value.")
		}
		rawAll[k] = b
	}
	for _, k := range keys {
		if err := setOne(p+"/set/"+k, r, k, rawAll[k], rawAll); err != nil {
			return err
		}
	}
	for k := range rawAll {
		switch k {
		case "required_status_ids", "required_status_categories":
			if _, ok := rawAll["required_mode"]; !ok {
				return invalidAt(p+"/set/"+k, "invalid", "Set required_mode together with its targets.")
			}
		case "editable_by":
			if _, ok := rawAll["edit_mode"]; !ok {
				return invalidAt(p+"/set/"+k, "invalid", "Set edit_mode together with editable_by.")
			}
		case "default_value":
			if _, ok := rawAll["default_kind"]; !ok {
				return invalidAt(p+"/set/"+k, "invalid", "Set default_kind together with default_value.")
			}
		}
	}
	return nil
}

func strict(raw json.RawMessage, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && !d.More()
}

func oneOf(p string, raw json.RawMessage, allowed []string) (*string, error) {
	var s string
	if !strict(raw, &s) || !slices.Contains(allowed, s) {
		return nil, invalidAt(p, "invalid_enum", "Not an allowed value.")
	}
	return &s, nil
}

func asBool(p string, raw json.RawMessage) (*bool, error) {
	var b bool
	if !strict(raw, &b) {
		return nil, invalidAt(p, "invalid_type", "Expected true or false.")
	}
	return &b, nil
}

func uuids(p string, raw json.RawMessage, max int) ([]uuid.UUID, error) {
	var s []uuid.UUID
	if !strict(raw, &s) {
		return nil, invalidAt(p, "invalid_uuid", "Expected a list of ids.")
	}
	if len(s) > max {
		return nil, invalidAt(p, "too_many_items", "Too many ids.")
	}
	return s, nil
}
