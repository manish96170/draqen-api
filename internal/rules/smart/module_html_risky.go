package smart

import "strings"

// riskyNames are elements after whose opening (or closing) tag a browser may parse the rest in a context this
// package does not model: raw text, foreign content (svg, math), scripting-dependent content (noscript, template),
// embedded documents, and elements that change URL resolution or behaviour.
var riskyNames = map[string]bool{
	"script": true, "style": true, "svg": true, "math": true, "noscript": true, "template": true,
	"iframe": true, "object": true, "embed": true, "applet": true, "frame": true, "frameset": true,
	"noembed": true, "noframes": true, "xmp": true, "plaintext": true, "base": true, "meta": true, "link": true,
}

// riskyLiteral returns the first risky opener in the literal parts of the template, or "". Matching is ASCII
// case-insensitive: `<` or `</`, then a tag name ended by whitespace, '/', '>' or the end of the literal part, and
// `<!` (comments, CDATA, doctype), `<?` and `</` followed by a non-letter other than '>' (a bogus comment) anywhere.
func (t *Template) riskyLiteral() string {
	for _, p := range t.Parts {
		if p.Expr == nil {
			if r := riskyIn(p.Text); r != "" {
				return r
			}
		}
	}
	return ""
}

func riskyIn(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		j := i + 1
		if j < len(s) && s[j] == '/' {
			j++
		}
		if j < len(s) && (s[j] == '!' || s[j] == '?') {
			return "<" + s[i+1:j+1]
		}
		if j > i+1 && j < len(s) && !isLetter(s[j]) && s[j] != '>' {
			return "</ (a bogus comment)"
		}
		k := j
		for k < len(s) && !isHTMLSpace(s[k]) && s[k] != '/' && s[k] != '>' {
			k++
		}
		if name := strings.ToLower(s[j:k]); riskyNames[name] {
			return "<" + name + ">"
		}
	}
	return ""
}
