package issueviews

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// MaxDisplayBytes is the CHECK of saved_view_user_state.display (octet_length of the text form).
const MaxDisplayBytes = 16384

// ParseDisplay decodes one display options document and validates it. Unknown keys, wrong types and out-of-range values are
// reported as validation_failed with one field error each (paths start at field).
func ParseDisplay(raw []byte, field string) (Display, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, apperr.Validation(apperr.FieldError{Path: field, Code: "invalid_json", Message: "Not valid JSON."})
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, apperr.Validation(apperr.FieldError{Path: field, Code: "invalid_json", Message: "Trailing data."})
	}
	return validateDisplay(v, field)
}

// validateDisplay validates an already decoded document (json.Number numbers) and returns it as a Display.
func validateDisplay(v any, field string) (Display, error) {
	p := &problems{}
	p.check(field, v, displayRule)
	if len(p.list) > 0 {
		return nil, apperr.Validation(p.list...)
	}
	d := Display(v.(map[string]any))
	if b, _ := json.Marshal(d); len(b) > MaxDisplayBytes {
		return nil, apperr.Validation(apperr.FieldError{Path: field, Code: "too_large", Message: "At most 16384 bytes."})
	}
	return d, nil
}

// CheckCollapsed validates the collapsed_groups list of a PUT body.
func CheckCollapsed(groups []string) error {
	items := make([]any, len(groups))
	for i, g := range groups {
		items[i] = g
	}
	p := &problems{}
	p.check("collapsed_groups", items, collapsedRule)
	if len(p.list) > 0 {
		return apperr.Validation(p.list...)
	}
	return nil
}

// Resolve returns the effective display of a view for one user: the view display overlaid by the user override (F08 3.4, levels 2
// over 3). The merge is shallow per top-level key, except that board is merged per key; columns (and every other key) is replaced
// whole. Both inputs are validated, so an unknown key in either is rejected. The result never aliases the inputs. The TS twin is
// resolveDisplay.ts in draqen-ui; both run testdata/display_resolve.json.
func Resolve(view, user Display) (Display, error) {
	if _, err := validateDisplay(map[string]any(view), "view_display"); err != nil {
		return nil, err
	}
	if _, err := validateDisplay(map[string]any(user), "display"); err != nil {
		return nil, err
	}
	out := Display{}
	for k, v := range view {
		out[k] = clone(v)
	}
	for k, v := range user {
		base, isMap := out[k].(map[string]any)
		over, overMap := v.(map[string]any)
		if k == "board" && isMap && overMap {
			for bk, bv := range over {
				base[bk] = clone(bv)
			}
			continue
		}
		out[k] = clone(v)
	}
	return out, nil
}

func clone(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = clone(e)
		}
		return m
	case []any:
		a := make([]any, len(t))
		for i, e := range t {
			a[i] = clone(e)
		}
		return a
	}
	return v
}
