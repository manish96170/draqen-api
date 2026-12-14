package fieldcfg_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

var (
	team = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	typ  = uuid.MustParse("00000000-0000-4000-8000-0000000000b1")
)

func sp(s string) *string { return &s }
func bp(b bool) *bool     { return &b }

func rowAt(level int) fieldcfg.Row {
	r := fieldcfg.Row{Field: "custom:env"}
	if level&1 != 0 {
		r.Team = &team
	}
	if level&2 != 0 {
		r.IssueType = &typ
	}
	return r
}

func base() fieldcfg.FieldDefault { return fieldcfg.CustomDefault("env", "select") }

func TestLevelsAndScopes(t *testing.T) {
	for lvl, want := range []string{"workspace", "team", "type", "team+type"} {
		r := rowAt(lvl)
		if r.Level() != lvl || r.Scope() != want {
			t.Fatalf("level %d: %d %s", lvl, r.Level(), r.Scope())
		}
	}
}

// Every pair of layers: the more specific one wins, whichever order the rows arrive in.
func TestEveryLayerPairMoreSpecificWins(t *testing.T) {
	for lo := 0; lo < 4; lo++ {
		for hi := lo + 1; hi < 4; hi++ {
			a, b := rowAt(lo), rowAt(hi)
			a.CustomerEditable, b.CustomerEditable = sp("never"), sp("always")
			for _, rows := range [][]fieldcfg.Row{{a, b}, {b, a}} {
				got, src := fieldcfg.Fold(base(), rows)
				if got.CustomerEditable != "always" || src["customer_editable"] != b.Scope() {
					t.Errorf("layers %d<%d: %q from %q", lo, hi, got.CustomerEditable, src["customer_editable"])
				}
			}
		}
	}
}

func TestUnitRules(t *testing.T) {
	cat := []string{"completed"}
	t.Run("required unit clears targets of a lower layer", func(t *testing.T) {
		lo, hi := rowAt(0), rowAt(1)
		lo.RequiredMode, lo.RequiredStatusCategories = sp("on_transition"), cat
		hi.RequiredMode = sp("always")
		got, _ := fieldcfg.Fold(base(), []fieldcfg.Row{lo, hi})
		if len(got.RequiredStatusCategories) != 0 || got.RequiredStatusIDs == nil {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("targets without mode are ignored", func(t *testing.T) {
		r := rowAt(0)
		r.RequiredStatusCategories = cat
		got, src := fieldcfg.Fold(base(), []fieldcfg.Row{r})
		if len(got.RequiredStatusCategories) != 0 || len(src) != 0 {
			t.Fatalf("%+v %v", got, src)
		}
	})
	t.Run("none clears default, static keeps it, other kinds drop the value", func(t *testing.T) {
		a, b := rowAt(0), rowAt(1)
		a.DefaultKind, a.DefaultValue = sp("static"), []byte(`"x"`)
		for kind, wantVal := range map[string]string{"none": "", "static": "", "current_user": "", "team_default": ""} {
			b.DefaultKind, b.DefaultValue = sp(kind), nil
			got, _ := fieldcfg.Fold(base(), []fieldcfg.Row{a, b})
			if string(got.DefaultValue) != wantVal || got.DefaultKind != kind {
				t.Errorf("%s: %s", kind, got.DefaultValue)
			}
		}
	})
	t.Run("edit unit without editable_by resets it", func(t *testing.T) {
		a, b := rowAt(0), rowAt(2)
		a.EditMode, a.EditableBy = sp("restricted"), &fieldcfg.EditableBy{RoleIDs: []uuid.UUID{team}}
		b.EditMode = sp("anyone")
		got, _ := fieldcfg.Fold(base(), []fieldcfg.Row{a, b})
		if got.EditableBy != nil || got.EditMode != "anyone" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("same level rows apply in input order", func(t *testing.T) {
		a, b := rowAt(0), rowAt(0)
		a.IsVisible, b.IsVisible = bp(true), bp(false)
		got, _ := fieldcfg.Fold(base(), []fieldcfg.Row{a, b})
		if got.IsVisible {
			t.Fatal("later row must win")
		}
	})
}

func TestFoldDoesNotMutateInputs(t *testing.T) {
	b := base()
	b.LabelI18n["en"] = "x"
	r := rowAt(1)
	r.LabelI18n, r.Placement = map[string]string{"en": "y"}, map[string]bool{"board_card": true}
	before := b.Placement["board_card"]
	got, _ := fieldcfg.Fold(b, []fieldcfg.Row{r})
	got.LabelI18n["zz"] = "z"
	if b.LabelI18n["en"] != "x" || len(b.LabelI18n) != 1 || b.Placement["board_card"] != before || r.LabelI18n["en"] != "y" {
		t.Fatal("inputs mutated")
	}
}
