package smart

import (
	"html"
	"regexp"
	"strings"
)

var (
	schemeRe     = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.\-]*:`)
	staticHostRe = regexp.MustCompile(`^(?i:https?)://[^/?#]+[/?#]`)
)

// normalizeURL applies what browsers do before reading a scheme: tab, newline and carriage return are removed
// anywhere, and leading control characters and spaces are stripped.
func normalizeURL(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	return strings.TrimLeftFunc(s, func(r rune) bool { return r <= 0x20 })
}

// urlStatic is the verdict on the static text before an expression in a URL attribute value.
type urlStatic uint8

const (
	urlBad   urlStatic = iota // forbidden scheme or a prefix that is not known to be safe
	urlSafe                   // a safe static prefix: it fixes a relative or allowed absolute URL
	urlStart                  // nothing before the expression: it starts the URL, so what FOLLOWS it matters
)

// classifyURLPrefix judges the literal text before an expression. The prefix is HTML-entity decoded first (the
// browser decodes attribute values), so `&#106;avascript:` is seen as javascript:. Allowed prefixes: none, a path
// or fragment or query start (/ # ? ./ ../), an http(s) URL whose host is fully static, mailto: and tel:.
func classifyURLPrefix(prefix string) urlStatic {
	p := normalizeURL(html.UnescapeString(prefix))
	switch {
	case p == "":
		return urlStart
	case schemeRe.MatchString(p):
		scheme := strings.ToLower(p[:strings.IndexByte(p, ':')])
		if scheme == "mailto" || scheme == "tel" || (scheme == "http" || scheme == "https") && staticHostRe.MatchString(p) {
			return urlSafe
		}
		return urlBad
	}
	for _, ok := range []string{"/", "#", "?", "./", "../"} {
		if strings.HasPrefix(p, ok) {
			return urlSafe
		}
	}
	return urlBad
}

// CodeURLScheme is the eval error when the final value of a URL attribute has a scheme that is not allowed.
const CodeURLScheme = "rules.smart_url_scheme"

// urlSchemeOK is the allow-list for a rendered URL: a relative reference, or http, https, mailto or tel.
func urlSchemeOK(v string) bool {
	p := normalizeURL(v)
	if !schemeRe.MatchString(p) {
		return true
	}
	switch strings.ToLower(p[:strings.IndexByte(p, ':')]) {
	case "http", "https", "mailto", "tel":
		return true
	}
	return false
}

// finalURLCheck is the defence in depth of Eval: the rendered output is tokenized again (substituted values are
// escaped, so the structure equals the template's) and the start of every URL attribute value that holds an
// expression must pass urlSchemeOK after the browser's entity decoding. A structural mismatch fails closed.
func (t *Template) finalURLCheck(out string) error {
	if len(t.htmlURLs) == 0 {
		return nil
	}
	h := &htracker{}
	h.feed(out)
	if len(h.urls) != t.htmlURLCount {
		return errAt(CodeURLScheme, 0, "URL attribute structure changed during rendering")
	}
	for _, u := range h.urls {
		if t.htmlURLs[u.ord] && !urlSchemeOK(html.UnescapeString(u.val)) {
			return errAt(CodeURLScheme, 0, "URL attribute value has a scheme that is not allowed")
		}
	}
	return nil
}
