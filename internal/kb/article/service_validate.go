// kb:authoring

package article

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

func (f *fields) title(v string) string {
	v = strings.TrimSpace(v)
	switch n := utf8.RuneCountInString(v); {
	case n < 1:
		f.add("title", "required", "Required.")
	case n > MaxTitleLen:
		f.add("title", "too_long", "At most 200 characters.")
	}
	return v
}

func (f *fields) summary(v *string) {
	if v != nil && utf8.RuneCountInString(*v) > MaxSummaryLen {
		f.add("summary", "too_long", "At most 300 characters.")
	}
}

func (f *fields) slug(v string) {
	if !kb.ValidSlug(v) {
		f.add("slug", "invalid", "Use lower case letters, digits and single hyphens, at most 80 characters.")
	}
}

// NormalizeTags trims and lower-cases the tags, drops empty ones and duplicates, and enforces RULE-16: at most 20 tags of at most 40
// characters. A tag that starts with an underscore is an internal label (readers strip it).
func NormalizeTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	var f fields
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		switch {
		case t == "":
			f.add("tags", "invalid", "A tag cannot be empty.")
		case utf8.RuneCountInString(t) > MaxTagLen:
			f.add("tags", "too_long", "A tag has at most 40 characters.")
		case !seen[t]:
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) > MaxTags {
		f.add("tags", "too_many", "At most 20 tags.")
	}
	return out, f.err()
}

// ValidateCreate checks and normalises a CreateInput: title trimmed, audience defaulted to internal (RULE-1), tags normalised, language
// and slug shape checked. The body is normalised by the caller.
func ValidateCreate(in CreateInput) (CreateInput, error) {
	var f fields
	in.Title = f.title(in.Title)
	f.summary(in.Summary)
	if in.Audience == "" {
		in.Audience = kb.AudienceInternal
	} else if !in.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	if in.Slug != "" {
		f.slug(in.Slug)
	}
	if utf8.RuneCountInString(in.Language) > MaxLanguageLen {
		f.add("language", "too_long", "Too long.")
	}
	tags, err := NormalizeTags(in.Tags)
	if err != nil {
		f = append(f, err.(*apperr.Error).Fields...)
	}
	in.Tags = tags
	return in, f.err()
}

// ValidateUpdate checks the fields an UpdateInput carries: expected_version is required (RULE-11): missing, zero and negative are refused.
func ValidateUpdate(in UpdateInput) (UpdateInput, error) {
	var f fields
	if in.ExpectedVersion <= 0 {
		f.add("expected_version", "required", "Required and positive.")
	}
	if in.Title != nil {
		t := f.title(*in.Title)
		in.Title = &t
	}
	if in.Summary.Set {
		f.summary(in.Summary.Val)
	}
	if in.Slug != nil {
		f.slug(*in.Slug)
	}
	if in.Audience != nil && !in.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	if in.Tags.Set {
		tags, err := NormalizeTags(in.Tags.Val)
		if err != nil {
			f = append(f, err.(*apperr.Error).Fields...)
		}
		in.Tags.Val = tags
	}
	return in, f.err()
}

// ValidateDelete requires the expected version.
func ValidateDelete(in DeleteInput) error {
	if in.ExpectedVersion <= 0 {
		return fieldErr("expected_version", "required", "Required and positive.")
	}
	return nil
}
