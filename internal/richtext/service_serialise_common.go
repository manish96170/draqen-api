package richtext

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LinkResolver supplies what a stored document does not carry: labels of mentions and issue links are never stored (RULE-5), and
// files are referenced by id only. Every answer is treated as untrusted: labels are escaped and URLs go through the same scheme
// allow-list as the document's own links. A nil resolver (and a false answer) renders the neutral fallbacks "@user", "issue"
// and, for images, their alt text (email) or the relative file path (Markdown).
type LinkResolver interface {
	UserLabel(userID string) (label string, ok bool)
	IssueRef(issueID string) (key, href string, ok bool)
	FileURL(fileID string) (href string, ok bool)
}

// Output bounds. The input is already capped by Normalize (2 MiB JSON, depth 20, 20 000 nodes); escaping and container prefixes
// can grow it, so the output is capped too.
const (
	maxRenderDepth = 32
	maxOutput      = 8 << 20
	maxURL         = 2048
)

var (
	linkSchemes  = set("http", "https", "mailto", "tel")
	imageSchemes = set("http", "https")
)

// safeURL returns raw when it is a relative reference or uses one of schemes. javascript:, data:, vbscript: and every other
// scheme, protocol-relative URLs, backslashes, spaces and control characters are refused.
func safeURL(raw string, schemes map[string]bool) (string, bool) {
	if raw == "" || len(raw) > maxURL || !utf8.ValidString(raw) || strings.Contains(raw, `\`) {
		return "", false
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", false
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	switch {
	case u.Scheme == "":
		return raw, !strings.HasPrefix(raw, "//")
	case !schemes[u.Scheme]:
		return "", false
	case u.Scheme == "http" || u.Scheme == "https":
		return raw, u.Host != "" && u.Opaque == ""
	}
	return raw, u.Opaque != "" || u.Path != ""
}

// cleanText makes untrusted text printable: invalid UTF-8 and C0/C1 controls become U+FFFD, CR and CRLF become LF.
func cleanText(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r < 0xa0) {
			return '\uFFFD'
		}
		return r
	}, s)
}

// loadDoc validates the envelope with Normalize (so only schema v1 nodes and marks reach the renderers) and returns the canonical
// root; nil means an empty document.
func loadDoc(d Doc) (map[string]any, error) {
	if len(d.Doc) == 0 {
		d.Doc = json.RawMessage("null")
	}
	env, err := json.Marshal(d)
	if err != nil {
		return nil, bad("doc", codeBadAttr)
	}
	out, err := Normalize(env, Options{Profile: ProfileDocument})
	if err != nil || len(out.Canonical.Doc) == 0 {
		return nil, err
	}
	var root map[string]any
	if err := json.Unmarshal(out.Canonical.Doc, &root); err != nil {
		return nil, bad("doc", codeBadAttr)
	}
	return root, nil
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

func kidsOf(n map[string]any) []map[string]any {
	raw, _ := n["content"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, k := range raw {
		if m := asMap(k); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func attrStr(n map[string]any, k string) string { s, _ := asMap(n["attrs"])[k].(string); return s }

func attrInt(n map[string]any, k string) int { f, _ := asMap(n["attrs"])[k].(float64); return int(f) }

func attrBool(n map[string]any, k string) bool { b, _ := asMap(n["attrs"])[k].(bool); return b }

type markSet struct {
	bold, italic, strike, code bool
	href                       string
}

func marksOf(n map[string]any) markSet {
	var m markSet
	arr, _ := n["marks"].([]any)
	for _, r := range arr {
		mk := asMap(r)
		switch mk["type"] {
		case "bold":
			m.bold = true
		case "italic":
			m.italic = true
		case "strike":
			m.strike = true
		case "code":
			m.code = true
		case "link":
			m.href, _ = asMap(mk["attrs"])["href"].(string)
		}
	}
	return m
}

func textOfKids(n map[string]any) string {
	var b strings.Builder
	for _, k := range kidsOf(n) {
		s, _ := k["text"].(string)
		b.WriteString(s)
	}
	return cleanText(b.String())
}

func resolveUser(r LinkResolver, id string) string {
	if r != nil {
		if l, ok := r.UserLabel(id); ok && strings.TrimSpace(l) != "" {
			return cleanText(l)
		}
	}
	return "user"
}

func resolveIssue(r LinkResolver, id string) (key, href string) {
	if r != nil {
		if k, h, ok := r.IssueRef(id); ok && strings.TrimSpace(k) != "" {
			return cleanText(k), h
		}
	}
	return "issue", ""
}

func resolveFile(r LinkResolver, id string) string {
	if r != nil {
		if u, ok := r.FileURL(id); ok {
			return u
		}
	}
	return ""
}

var errRender = errors.New("richtext: render failed")

// recoverRender turns a panic (a resolver that panics, for instance) into an error so that the caller never crashes.
func recoverRender(out *string, err *error) {
	if recover() != nil {
		*out, *err = "", errRender
	}
}
