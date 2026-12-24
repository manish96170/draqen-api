package fieldcfg

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

func itoa(i int) string { return strconv.Itoa(i) }

// setOne sets one attribute. A unit is replaced as a whole: setting required_mode drops the targets the row had unless the same set names them.
func setOne(p string, r *Row, k string, raw json.RawMessage, all map[string]json.RawMessage) error {
	var err error
	switch k {
	case "is_visible":
		r.IsVisible, err = asBool(p, raw)
	case "customer_visible":
		r.CustomerVisible, err = asBool(p, raw)
	case "customer_editable":
		r.CustomerEditable, err = oneOf(p, raw, []string{CustomerNever, CustomerUntilTriaged, CustomerAlways})
	case "required_mode":
		err = setRequired(p, r, raw, all)
	case "required_status_ids", "required_status_categories", "editable_by", "default_value":
		// handled with their unit
	case "edit_mode":
		err = setEdit(p, r, raw, all)
	case "default_kind":
		err = setDefault(p, r, raw, all)
	case "label_i18n":
		r.LabelI18n, err = i18n(p, raw)
	case "help_i18n":
		r.HelpI18n, err = i18n(p, raw)
	case "group_key":
		r.GroupKey, err = oneOf(p, raw, groupKeys)
	case "sort_key":
		var s string
		if !strict(raw, &s) || s == "" || len(s) > 64 {
			return invalidAt(p, "invalid", "A sort key is 1 to 64 characters.")
		}
		r.SortKey = &s
	case "placement":
		r.Placement, err = placement(p, raw)
	default:
		return invalidAt(p, "invalid_enum", "Unknown attribute.")
	}
	return err
}

func setRequired(p string, r *Row, raw json.RawMessage, all map[string]json.RawMessage) error {
	m, err := oneOf(p, raw, []string{RequiredNever, RequiredOnCreate, RequiredOnTransition, RequiredAlways})
	if err != nil {
		return err
	}
	r.RequiredMode, r.RequiredStatusIDs, r.RequiredStatusCategories = m, nil, nil
	ids, cats := all["required_status_ids"], all["required_status_categories"]
	if *m != RequiredOnTransition {
		if ids != nil || cats != nil {
			return invalidAt(p, "invalid", "Targets belong to on_transition only.")
		}
		return nil
	}
	if ids != nil {
		if r.RequiredStatusIDs, err = uuids(p+"/required_status_ids", ids, maxStatuses); err != nil {
			return err
		}
	}
	if cats != nil {
		var c []string
		if !strict(cats, &c) || len(c) > len(categories) {
			return invalidAt(p+"/required_status_categories", "invalid_enum", "Not a list of categories.")
		}
		for _, x := range c {
			if !slices.Contains(categories, x) {
				return invalidAt(p+"/required_status_categories", "invalid_enum", "Unknown category.")
			}
		}
		r.RequiredStatusCategories = c
	}
	if len(r.RequiredStatusIDs)+len(r.RequiredStatusCategories) == 0 {
		return invalidAt(p, "required", "on_transition needs statuses or categories.")
	}
	return nil
}

func setEdit(p string, r *Row, raw json.RawMessage, all map[string]json.RawMessage) error {
	m, err := oneOf(p, raw, []string{EditAnyone, EditRestricted})
	if err != nil {
		return err
	}
	r.EditMode, r.EditableBy = m, nil
	eb := all["editable_by"]
	if *m == EditAnyone {
		if eb != nil {
			return invalidAt(p, "invalid", "editable_by belongs to restricted only.")
		}
		return nil
	}
	var v struct {
		RoleIDs  []uuid.UUID `json:"role_ids"`
		GroupIDs []uuid.UUID `json:"group_ids"`
	}
	if eb == nil || !strict(eb, &v) || len(v.RoleIDs)+len(v.GroupIDs) > maxSubjects {
		return invalidAt(p, "required", "restricted needs editable_by {role_ids, group_ids}.")
	}
	r.EditableBy = &EditableBy{RoleIDs: nonNilIDs(v.RoleIDs), GroupIDs: nonNilIDs(v.GroupIDs)}
	return nil
}

func setDefault(p string, r *Row, raw json.RawMessage, all map[string]json.RawMessage) error {
	m, err := oneOf(p, raw, []string{DefaultNone, DefaultStatic, DefaultCurrentUser, DefaultTeamDefault, DefaultRoleDefault})
	if err != nil {
		return err
	}
	r.DefaultKind, r.DefaultValue = m, nil
	v := all["default_value"]
	if *m != DefaultStatic {
		if v != nil {
			return invalidAt(p, "invalid", "default_value belongs to static only.")
		}
		return nil
	}
	if len(v) == 0 || string(v) == "null" {
		return invalidAt(p, "required", "static needs default_value.")
	}
	if len(v) > maxDefault {
		return invalidAt(p, "too_large", "default_value is too large.")
	}
	r.DefaultValue = slices.Clone(v)
	return nil
}
