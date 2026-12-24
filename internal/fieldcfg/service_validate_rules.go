package fieldcfg

import (
	"encoding/json"
	"slices"

	"github.com/google/uuid"
)

// builtinRules is RULE-44: fixed fields stay visible and always required, req:no fields are never required, hide:no fields stay visible.
func builtinRules(rep *Report, r *Row, p string, fact FieldFact) {
	if fact.Kind != KindBuiltin {
		return
	}
	var b Builtin
	for i := range registry {
		if BuiltinRef(registry[i].Key) == r.Field {
			b = registry[i]
		}
	}
	bad := func(sub string) {
		rep.Errors = append(rep.Errors, Issue{Code: "invalid", Path: p + sub, Params: map[string]any{"field": r.Field}})
	}
	if (b.Fixed || !b.Hide) && r.IsVisible != nil && !*r.IsVisible {
		bad("/is_visible")
	}
	if b.Fixed && r.RequiredMode != nil && *r.RequiredMode != RequiredAlways {
		bad("/required_mode")
	}
	if !b.Req && !b.Fixed && r.RequiredMode != nil && *r.RequiredMode != RequiredNever {
		bad("/required_mode")
	}
	if !b.Cust && (r.CustomerVisible != nil && *r.CustomerVisible || r.CustomerEditable != nil && *r.CustomerEditable != CustomerNever) {
		rep.Warnings = append(rep.Warnings, Issue{Code: "invalid", Path: p + "/customer_visible", Params: map[string]any{"ignored": true}})
	}
}

func rowRules(rep *Report, doc Doc, r *Row, p string, fact FieldFact, f Facts) error {
	req := r.RequiredMode != nil && *r.RequiredMode != RequiredNever
	if req && r.IsVisible != nil && !*r.IsVisible {
		rep.Warnings = append(rep.Warnings, Issue{Code: CodeHiddenButRequired, Path: p})
	}
	if r.CustomerEditable != nil && *r.CustomerEditable != CustomerNever && customerHidden(doc, r, fact) {
		rep.Errors = append(rep.Errors, Issue{Code: CodeCustomerNotVisible, Path: p + "/customer_editable"})
	}
	if req && fact.Kind == KindCustom && *r.RequiredMode != RequiredOnTransition && noCustomerPrompt(doc, r, fact) {
		rep.Errors = append(rep.Errors, Issue{Code: CodeRequiredWithoutDefault, Path: p + "/required_mode"})
	}
	if r.DefaultKind == nil {
		return nil
	}
	switch *r.DefaultKind {
	case DefaultCurrentUser, DefaultRoleDefault:
		if fact.Type != "user" && fact.Type != "multiuser" && fact.Type != "assignees" && fact.Type != "reporter" && fact.Type != "user_list" {
			rep.Errors = append(rep.Errors, Issue{Code: CodeRoleFieldNotUser, Path: p + "/default_kind"})
		}
	case DefaultStatic:
		return staticDefault(rep, r, p, fact, f)
	}
	return nil
}

// noCustomerPrompt: required on create, visible to customers but not editable by them, and no default: a customer create flow cannot fill it.
func noCustomerPrompt(doc Doc, r *Row, fact FieldFact) bool {
	res := foldFor(doc, r, fact)
	return res.CustomerVisible && res.CustomerEditable == CustomerNever && (res.DefaultKind == DefaultNone || res.DefaultKind == "") && res.RequiredMode != RequiredNever
}

func foldFor(doc Doc, r *Row, fact FieldFact) Resolved {
	base := BuiltinDefault(0)
	if fact.Kind == KindCustom {
		base = CustomDefault(r.Field[len("custom:"):], fact.Type)
	} else {
		for i := range registry {
			if BuiltinRef(registry[i].Key) == r.Field {
				base = BuiltinDefault(i)
			}
		}
	}
	var rows []Row
	for _, o := range doc.FieldConfigs {
		if o.Field == r.Field && (o.Team == nil || (r.Team != nil && *o.Team == *r.Team)) && (o.IssueType == nil || (r.IssueType != nil && *o.IssueType == *r.IssueType)) {
			rows = append(rows, o)
		}
	}
	res, _ := Fold(base, rows)
	return res
}

// customerHidden folds the rows that apply to r (same or lower layers of the same field) and reports customer_visible false.
func customerHidden(doc Doc, r *Row, fact FieldFact) bool {
	return !foldFor(doc, r, fact).CustomerVisible
}

func staticDefault(rep *Report, r *Row, p string, fact FieldFact, f Facts) error {
	if fact.Kind != KindCustom || f.CheckDefault == nil {
		rep.Errors = append(rep.Errors, Issue{Code: "invalid", Path: p + "/default_kind"})
		return nil
	}
	if fact.Type == "select" {
		var s string
		if json.Unmarshal(r.DefaultValue, &s) == nil && f.DefaultOptionState != nil {
			if id, err := uuid.Parse(s); err == nil {
				ex, arch, err := f.DefaultOptionState(r.Field, id)
				if err != nil {
					return err
				}
				if ex && arch {
					rep.Errors = append(rep.Errors, Issue{Code: CodeOptionArchivedDefault, Path: p + "/default_value"})
					return nil
				}
			}
		}
	}
	code, err := f.CheckDefault(r.Field, r.DefaultValue)
	if err != nil {
		return err
	}
	if code != "" {
		rep.Errors = append(rep.Errors, Issue{Code: code, Path: p + "/default_value"})
	}
	return nil
}

// NewlyRequired lists the rows of next that make a custom field required where live did not (RULE-47 trigger), by index.
func NewlyRequired(live, next Doc) []int {
	was := map[string]bool{}
	for i := range live.FieldConfigs {
		r := &live.FieldConfigs[i]
		was[RowKey(r)] = r.RequiredMode != nil && *r.RequiredMode != RequiredNever
	}
	var out []int
	for i := range next.FieldConfigs {
		r := &next.FieldConfigs[i]
		if r.RequiredMode != nil && *r.RequiredMode != RequiredNever && !was[RowKey(r)] {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}
