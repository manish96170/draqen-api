package fieldcfg

import (
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// Builtin is one entry of the built-in field registry (data-model 4.1). Req, Cust and Hide are the flags req, cust and hide of the table;
// Fixed fields (title, status, issue_type) can be neither hidden nor lowered below always (RULE-44).
type Builtin struct {
	Key, Type, Group string
	Visible          bool
	Required         string
	CustVisible      bool
	CustEditable     string
	Req, Cust, Hide  bool
	Fixed            bool
}

func bi(key, typ, group string, v bool, r string, cv bool, ce string, req, cust, hide bool) Builtin {
	return Builtin{Key: key, Type: typ, Group: group, Visible: v, Required: r, CustVisible: cv, CustEditable: ce, Req: req, Cust: cust, Hide: hide}
}

// registry lists the built-in fields in the order of 4.1; the order is the default sort rank. Read it through Registry().
var registry = []Builtin{
	bi("title", "text", "", true, "always", true, "until_triaged", false, true, false),
	bi("description", "richtext", "", true, "never", true, "until_triaged", true, true, true),
	bi("acceptance_criteria", "richtext", "", true, "never", false, "never", true, false, true),
	bi("resolution_notes", "richtext", "", true, "never", false, "never", true, true, true),
	bi("resolution", "select", "classification", true, "never", true, "never", true, true, true),
	bi("status", "status", "people", true, "always", true, "never", false, true, false),
	bi("priority", "select", "people", true, "never", true, "never", true, true, true),
	bi("assignees", "user_list", "people", true, "never", true, "never", true, true, true),
	bi("reporter", "user", "people", true, "never", true, "never", false, true, true),
	bi("labels", "label_list", "classification", true, "never", false, "never", true, false, true),
	bi("components", "component_list", "classification", true, "never", false, "never", true, false, true),
	bi("issue_type", "issue_type", "classification", true, "always", true, "never", false, true, false),
	bi("project", "project", "planning", true, "never", false, "never", true, false, true),
	bi("milestone", "milestone", "planning", true, "never", false, "never", true, false, true),
	bi("cycle", "cycle", "planning", true, "never", false, "never", true, false, true),
	bi("parent", "issue_ref", "planning", true, "never", false, "never", true, false, true),
	bi("estimate", "number", "effort_dates", false, "never", false, "never", true, false, true),
	bi("original_estimate", "duration", "effort_dates", false, "never", false, "never", true, false, true),
	bi("remaining_estimate", "duration", "effort_dates", false, "never", false, "never", true, false, true),
	bi("time_spent", "duration", "effort_dates", false, "never", false, "never", true, false, true),
	bi("due_date", "date", "effort_dates", false, "never", false, "never", true, true, true),
	bi("start_date", "date", "effort_dates", false, "never", false, "never", true, false, true),
	bi("affects_versions", "version_list", "versions_env", false, "never", false, "never", true, true, true),
	bi("fix_versions", "version_list", "versions_env", false, "never", false, "never", true, true, true),
	bi("attachments", "attachments", "", true, "never", true, "always", true, true, true),
	bi("worklog", "worklog", "", true, "never", false, "never", false, false, true),
	bi("relations", "relations", "", true, "never", false, "never", false, false, true),
	bi("checklist", "checklist", "", true, "never", false, "never", false, false, true),
	bi("customer", "customer", "customer", true, "never", true, "never", false, true, true),
	bi("visible_to_customer", "checkbox", "customer", true, "never", false, "never", false, false, true),
	bi("sla", "sla", "customer", true, "never", false, "never", false, true, true),
}

func init() {
	for i := range registry {
		switch registry[i].Key {
		case "title", "status", "issue_type":
			registry[i].Fixed = true
		}
	}
}

// Registry returns a copy of the built-in field registry; the order is the sort rank.
func Registry() []Builtin { return slices.Clone(registry) }

// BuiltinRef is the field reference of a built-in key ("builtin:<key>").
func BuiltinRef(key string) string { return "builtin:" + key }

// CustomRef is the field reference of a custom field key ("custom:<key>").
func CustomRef(key string) string { return "custom:" + key }

// BuiltinDefault is the code default of a registry entry; its sort rank is the registry position.
func BuiltinDefault(i int) FieldDefault {
	b := registry[i]
	r := baseResolved(BuiltinRef(b.Key), KindBuiltin, b.Key, b.Type, b.Visible)
	r.RequiredMode, r.CustomerVisible, r.CustomerEditable = b.Required, b.CustVisible, b.CustEditable
	if b.Group != "" {
		g := b.Group
		r.GroupKey = &g
	}
	sk := fmt.Sprintf("r%03d", i)
	r.SortKey = &sk
	return r
}

// CustomDefault is the code default of a custom field: hidden, never required, group custom.
func CustomDefault(key, typ string) FieldDefault {
	r := baseResolved(CustomRef(key), KindCustom, key, typ, false)
	g := "custom"
	r.GroupKey = &g
	return r
}

func baseResolved(ref, kind, key, typ string, visible bool) Resolved {
	return Resolved{
		Field: ref, Kind: kind, Key: key, Type: typ, IsVisible: visible, RequiredMode: RequiredNever,
		RequiredStatusIDs: []uuid.UUID{}, RequiredStatusCategories: []string{}, CustomerEditable: CustomerNever, EditMode: EditAnyone,
		LabelI18n: map[string]string{}, HelpI18n: map[string]string{}, DefaultKind: DefaultNone,
		Placement: map[string]bool{"create_form": visible, "issue_sidebar": visible, "list_default_column": false, "board_card": false},
	}
}
