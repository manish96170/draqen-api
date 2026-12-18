// kb:authoring

package category

import (
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type fields []apperr.FieldError

func (f *fields) add(path, code, msg string) {
	*f = append(*f, apperr.FieldError{Path: path, Code: code, Message: msg})
}

func (f fields) err() error {
	if len(f) == 0 {
		return nil
	}
	return apperr.Validation(f...)
}

func (f *fields) text(path, v string, min, max int) {
	switch n := utf8.RuneCountInString(v); {
	case n < min:
		f.add(path, "required", "Required.")
	case n > max:
		f.add(path, "too_long", "Too long.")
	}
}

func (f *fields) optional(path string, v *string, max int) {
	if v != nil {
		f.text(path, *v, 0, max)
	}
}

// ValidateCreate checks and normalises a CreateInput (RULE-15 limits: name <= 120, description <= 500): name trimmed, audience defaulted
// to public, slug derived from the name when empty. The reserved-word check needs the depth and is the service's.
func ValidateCreate(in CreateInput) (CreateInput, error) {
	var f fields
	in.Name = strings.TrimSpace(in.Name)
	f.text("name", in.Name, 1, kb.MaxNameLen)
	f.optional("description", in.Description, kb.MaxDescLen)
	f.optional("icon", in.Icon, MaxIconLen)
	if in.Audience == "" {
		in.Audience = kb.AudiencePublic
	}
	if !in.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	if in.Slug == "" {
		in.Slug = kb.Slugify(in.Name)
	} else if !kb.ValidSlug(in.Slug) || len(in.Slug) > MaxExplicitSlugLen {
		f.add("slug", "invalid", "Use lower case letters, digits and single hyphens, at most 60 characters.")
	}
	if utf8.RuneCountInString(in.Language) > 35 {
		f.add("language", "too_long", "Too long.")
	}
	return in, f.err()
}

// ValidateUpdate checks the fields an UpdateInput carries.
func ValidateUpdate(in UpdateInput) error {
	var f fields
	if in.ExpectedVersion <= 0 {
		f.add("expected_version", "required", "Required.")
	}
	if in.Name != nil {
		f.text("name", strings.TrimSpace(*in.Name), 1, kb.MaxNameLen)
	}
	if in.Slug != nil && (!kb.ValidSlug(*in.Slug) || len(*in.Slug) > MaxExplicitSlugLen) {
		f.add("slug", "invalid", "Use lower case letters, digits and single hyphens, at most 60 characters.")
	}
	if in.Description.Set {
		f.optional("description", in.Description.Val, kb.MaxDescLen)
	}
	if in.Icon.Set {
		f.optional("icon", in.Icon.Val, MaxIconLen)
	}
	if in.Audience != nil && !in.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	return f.err()
}
