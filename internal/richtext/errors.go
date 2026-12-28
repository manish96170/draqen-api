package richtext

import (
	"errors"
	"net/url"
	"strconv"
	"unicode"
)

// RULE-2 codes this package raises. richtext_bad_file, richtext_bad_mention and richtext_bad_issue_link are decided against
// workspace data (file state, member list, visibility), so the callers raise them from the ids that Normalize extracts.
const (
	codeUnknownNode = "richtext_unknown_node"
	codeUnknownMark = "richtext_unknown_mark"
	codeBadAttr     = "richtext_bad_attr"
	codeTooDeep     = "richtext_too_deep"
	codeTooLarge    = "richtext_too_large"
	codeBadLink     = "richtext_bad_link"
)

// Limits of F05 RULE-2 and section 8.1.
const (
	maxDepth   = 20
	maxNodes   = 20000
	maxText    = 1 << 20
	maxJSON    = 2 << 20
	maxPreview = 500
	maxRows    = 50
	maxCols    = 20
	maxNest    = 64 // raw JSON nesting, bounds the parser before node depth is known
)

// ValidationError names the rejected JSON path and the RULE-2 code (HTTP 422 validation_failed).
type ValidationError struct {
	Path string
	Code string
}

func (e ValidationError) Error() string { return e.Code + " at " + e.Path }

func bad(path, code string) error { return ValidationError{Path: path, Code: code} }

// surrogatesOK reports whether every \uD800-\uDFFF escape inside a string is part of a valid pair.
func surrogatesOK(b []byte) bool {
	hex4 := func(i int) (uint64, bool) {
		if i+4 > len(b) {
			return 0, false
		}
		v, err := strconv.ParseUint(string(b[i:i+4]), 16, 16)
		return v, err == nil
	}
	inStr := false
	for i := 0; i < len(b); i++ {
		switch {
		case !inStr:
			inStr = b[i] == '"'
		case b[i] == '"':
			inStr = false
		case b[i] == '\\' && i+1 < len(b):
			i++
			if b[i] != 'u' {
				continue
			}
			r, ok := hex4(i + 1)
			i += 4
			if !ok || r < 0xD800 || r >= 0xE000 {
				continue
			}
			lo, ok := uint64(0), false
			if r < 0xDC00 && i+2 < len(b) && b[i+1] == '\\' && b[i+2] == 'u' {
				lo, ok = hex4(i + 3)
			}
			if !ok || lo < 0xDC00 || lo >= 0xE000 {
				return false
			}
			i += 6
		}
	}
	return true
}

// validHref allows the schemes http, https, mailto and tel only; any control or space character, a missing host and an
// overlong value are refused (RULE-2 richtext_bad_link).
func validHref(h string) bool {
	if len(h) == 0 || len(h) > 2048 {
		return false
	}
	for _, r := range h {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	u, err := url.Parse(h)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != "" && u.Opaque == ""
	case "mailto", "tel":
		return u.Opaque != "" || u.Path != ""
	}
	return false
}

func (w *walker) markAttrs(typ string, raw any, path string) (map[string]any, error) {
	in, ok := map[string]any{}, true
	if raw != nil {
		in, ok = raw.(map[string]any)
	}
	key := map[string]string{"link": "href", "commentAnchor": "mark_id"}[typ]
	if !ok || (key == "" && len(in) > 0) {
		return nil, bad(path, codeBadAttr)
	}
	for _, k := range sortedKeys(in) {
		if k != key {
			return nil, bad(path+"."+k, codeBadAttr)
		}
	}
	if key == "" {
		return nil, nil
	}
	v, present := in[key]
	if !present {
		return nil, bad(path+"."+key, codeBadAttr)
	}
	if typ == "link" {
		if h, isStr := v.(string); isStr && !validHref(h) {
			return nil, bad(path+".href", codeBadLink)
		} else if !isStr {
			return nil, bad(path+".href", codeBadAttr)
		}
		return map[string]any{"href": v}, nil
	}
	id, err := w.id("mark", v)
	if err != nil {
		return nil, bad(path+".mark_id", codeBadAttr)
	}
	return map[string]any{"mark_id": id}, nil
}

var (
	// ErrBadHTMLProfile is returned by ToHTML when HTMLOptions.Profile is not one of the declared profiles.
	ErrBadHTMLProfile = errors.New("richtext: unknown html profile")
	// ErrAnchorNotFound is returned by Excerpt when no top-level heading has the requested anchor.
	ErrAnchorNotFound = errors.New("richtext: heading anchor not found")
	// ErrDiffTooLarge is returned by Diff when a document exceeds the block or step budget.
	ErrDiffTooLarge = errors.New("richtext: diff too large")
)
