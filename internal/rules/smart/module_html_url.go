package smart

import (
	"html"
	"regexp"
	"strings"
)

// CodeURLScheme is the runtime error for a value that would start a URL attribute with a forbidden scheme.
const CodeURLScheme = "rules.smart_url_scheme"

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
	urlSafe                   // a safe static prefix: the expression is a component
	urlStart                  // nothing before the expression: it starts the URL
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

// urlSchemeOK is the runtime allow-list for a value that starts a URL: a relative reference, or http, https,
// mailto or tel.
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
