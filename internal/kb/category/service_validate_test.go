package category_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestValidateCreate(t *testing.T) {
	long := strings.Repeat("x", 121)
	for _, tc := range []struct {
		name string
		in   category.CreateInput
		ok   bool
		slug string
	}{
		{"defaults", category.CreateInput{Name: "  Getting started "}, true, "getting-started"},
		{"explicit slug", category.CreateInput{Name: "A", Slug: "intro"}, true, "intro"},
		{"empty name", category.CreateInput{Name: " "}, false, ""},
		{"name too long", category.CreateInput{Name: long}, false, ""},
		{"bad slug", category.CreateInput{Name: "A", Slug: "Bad_Slug"}, false, ""},
		{"slug over 60", category.CreateInput{Name: "A", Slug: strings.Repeat("a", 61)}, false, ""},
		{"bad audience", category.CreateInput{Name: "A", Audience: "x"}, false, ""},
	} {
		out, err := category.ValidateCreate(tc.in)
		if (err == nil) != tc.ok || tc.ok && (out.Slug != tc.slug || out.Audience != kb.AudiencePublic) {
			t.Errorf("%s: %+v %v", tc.name, out, err)
		}
	}
	desc := strings.Repeat("d", 501)
	if _, err := category.ValidateCreate(category.CreateInput{Name: "A", Description: &desc}); err == nil {
		t.Error("description over 500 accepted")
	}
}

func TestValidateUpdate(t *testing.T) {
	bad, ok := "Bad Slug", "fine"
	empty := ""
	if category.ValidateUpdate(category.UpdateInput{Slug: &bad}) == nil || category.ValidateUpdate(category.UpdateInput{Name: &empty}) == nil {
		t.Error("invalid patch accepted")
	}
	if err := category.ValidateUpdate(category.UpdateInput{ExpectedVersion: 1, Slug: &ok, Icon: category.Some[*string](nil)}); err != nil {
		t.Errorf("valid patch refused: %v", err)
	}
}
