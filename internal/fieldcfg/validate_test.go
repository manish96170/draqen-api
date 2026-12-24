package fieldcfg_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

var (
	roleA  = uuid.MustParse("00000000-0000-7000-8000-0000000000d1")
	optArc = uuid.MustParse("00000000-0000-7000-8000-0000000000e1")
	fid    = uuid.MustParse("00000000-0000-7000-8000-0000000000f1")
)

func facts() fieldcfg.Facts {
	return fieldcfg.Facts{
		Fields: map[string]fieldcfg.FieldFact{
			"custom:env":    {Kind: "custom", Type: "text", ID: fid},
			"custom:pick":   {Kind: "custom", Type: "select", ID: fid},
			"custom:who":    {Kind: "custom", Type: "user", ID: fid},
			"custom:old":    {Kind: "custom", Type: "text", Archived: true},
			"builtin:title": {Kind: "builtin", Type: "text"}, "builtin:priority": {Kind: "builtin", Type: "select"},
			"builtin:estimate": {Kind: "builtin", Type: "number"}, "builtin:reporter": {Kind: "builtin", Type: "user"},
		},
		Statuses: map[uuid.UUID]bool{stat1: true}, Teams: map[uuid.UUID]bool{teamA: true}, Types: map[uuid.UUID]bool{typeA: true},
		Roles: map[uuid.UUID]bool{roleA: true}, Groups: map[uuid.UUID]bool{},
		CheckDefault: func(_ string, raw json.RawMessage) (string, error) {
			if string(raw) == `"bad"` {
				return "invalid_type", nil
			}
			return "", nil
		},
		DefaultOptionState: func(_ string, o uuid.UUID) (bool, bool, error) { return true, o == optArc, nil },
	}
}

func s(v string) *string { return &v }
func b(v bool) *bool     { return &v }

func run(t *testing.T, rows ...fieldcfg.Row) fieldcfg.Report {
	t.Helper()
	rep, err := fieldcfg.Validate(fieldcfg.Doc{V: 1, FieldConfigs: rows}, facts())
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func has(in []fieldcfg.Issue, code string) bool {
	for _, i := range in {
		if i.Code == code {
			return true
		}
	}
	return false
}

func TestCode_required_without_default_on_create(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:env", RequiredMode: s("on_create"), CustomerVisible: b(true)})
	if !has(rep.Errors, fieldcfg.CodeRequiredWithoutDefault) {
		t.Fatalf("%+v", rep)
	}
	if rep := run(t, fieldcfg.Row{Field: "custom:env", RequiredMode: s("on_create"), CustomerVisible: b(true), DefaultKind: s("static"), DefaultValue: json.RawMessage(`"x"`)}); has(rep.Errors, fieldcfg.CodeRequiredWithoutDefault) {
		t.Fatal("a default must satisfy it")
	}
	if rep := run(t, fieldcfg.Row{Field: "custom:env", RequiredMode: s("on_create")}); has(rep.Errors, fieldcfg.CodeRequiredWithoutDefault) {
		t.Fatal("not customer visible: no customer create flow")
	}
}

func TestCode_hidden_but_required(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:env", RequiredMode: s("always"), IsVisible: b(false)})
	if !has(rep.Warnings, fieldcfg.CodeHiddenButRequired) || has(rep.Errors, fieldcfg.CodeHiddenButRequired) || !rep.OK() {
		t.Fatalf("%+v", rep)
	}
}

func TestCode_customer_editable_not_visible(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:env", CustomerEditable: s("always")})
	if !has(rep.Errors, fieldcfg.CodeCustomerNotVisible) {
		t.Fatalf("%+v", rep)
	}
	if rep := run(t, fieldcfg.Row{Field: "custom:env", CustomerEditable: s("always"), CustomerVisible: b(true)}); has(rep.Errors, fieldcfg.CodeCustomerNotVisible) {
		t.Fatal("visible in the same row passes")
	}
	ws := fieldcfg.Row{Field: "custom:env", CustomerVisible: b(true)}
	tm := fieldcfg.Row{Field: "custom:env", Team: &teamA, CustomerEditable: s("always")}
	if rep := run(t, ws, tm); has(rep.Errors, fieldcfg.CodeCustomerNotVisible) {
		t.Fatal("inherited visibility passes")
	}
}

func TestCode_status_unknown(t *testing.T) {
	other := uuid.New()
	rep := run(t, fieldcfg.Row{Field: "custom:env", RequiredMode: s("on_transition"), RequiredStatusIDs: []uuid.UUID{other}})
	if !has(rep.Errors, fieldcfg.CodeStatusUnknown) {
		t.Fatalf("%+v", rep)
	}
}

func TestCode_option_archived_default(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:pick", DefaultKind: s("static"), DefaultValue: json.RawMessage(`"` + optArc.String() + `"`)})
	if !has(rep.Errors, fieldcfg.CodeOptionArchivedDefault) {
		t.Fatalf("%+v", rep)
	}
}

func TestCode_limit_exceeded(t *testing.T) {
	rows := make([]fieldcfg.Row, fieldcfg.MaxRows+1)
	rep, err := fieldcfg.Validate(fieldcfg.Doc{V: 1, FieldConfigs: rows}, facts())
	if err != nil || !has(rep.Errors, fieldcfg.CodeLimitExceeded) {
		t.Fatalf("%v %+v", err, rep.Errors)
	}
}

func TestCode_role_field_not_user_type(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:env", DefaultKind: s("current_user")})
	if !has(rep.Errors, fieldcfg.CodeRoleFieldNotUser) {
		t.Fatalf("%+v", rep)
	}
	if rep := run(t, fieldcfg.Row{Field: "custom:who", DefaultKind: s("current_user")}); !rep.OK() {
		t.Fatalf("%+v", rep)
	}
}

func TestCode_required_backfill(t *testing.T) {
	// covered with the database in the dbtest; here the pure helper
	live := fieldcfg.Doc{V: 1}
	next := fieldcfg.Doc{V: 1, FieldConfigs: []fieldcfg.Row{{Field: "custom:env", RequiredMode: s("always")}, {Field: "custom:who", RequiredMode: s("never")}}}
	if got := fieldcfg.NewlyRequired(live, next); len(got) != 1 || got[0] != 0 {
		t.Fatalf("%v", got)
	}
	if got := fieldcfg.NewlyRequired(next, next); len(got) != 0 {
		t.Fatalf("an unchanged requirement is not new: %v", got)
	}
}
