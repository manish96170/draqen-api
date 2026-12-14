package fieldcfg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func TestValuesGateSemantics(t *testing.T) {
	v := fieldcfg.Values{Reader: mapReader{}}
	after := state("builtin:resolution", `"fixed"`, "builtin:labels", `[]`, "builtin:description", `""`, "builtin:visible_to_customer", `false`, "builtin:estimate", `0`, "builtin:priority", `null`)
	for f, want := range map[string]bool{
		"builtin:resolution": false, "builtin:labels": true, "builtin:description": true,
		"builtin:visible_to_customer": false, "builtin:estimate": false, "builtin:priority": true, "builtin:milestone": true,
	} {
		if got, err := v.Empty(bg, after, f); err != nil || got != want {
			t.Errorf("%s = %v %v", f, got, err)
		}
	}
	for _, f := range []string{"builtin:nope", "custom:x", "plain"} {
		if _, err := v.Empty(bg, after, f); !errors.Is(err, fieldcfg.ErrUnknownField) {
			t.Errorf("%s: %v", f, err)
		}
	}
	v.Known = func(_ context.Context, f string) (bool, error) { return f == "custom:env", nil }
	if got, err := v.Empty(bg, after, "custom:env"); err != nil || !got {
		t.Errorf("custom known: %v %v", got, err)
	}
	if _, err := v.Empty(bg, after, "custom:zz"); !errors.Is(err, fieldcfg.ErrUnknownField) {
		t.Error("custom unknown")
	}
	if _, err := (fieldcfg.Values{}).Empty(bg, after, "builtin:title"); !errors.Is(err, fieldcfg.ErrUnknownField) {
		t.Error("no reader fails closed")
	}
}

func TestIsEmpty(t *testing.T) {
	for in, want := range map[string]bool{"": true, "null": true, `""`: true, "[]": true, " [ ] ": true, `" "`: false, "[1]": false, "false": false, "0": false, `{}`: false} {
		if fieldcfg.IsEmpty([]byte(in)) != want {
			t.Errorf("%q", in)
		}
	}
}
