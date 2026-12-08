package smart

import (
	"html"
	"strings"
)

// strictURLOK judges a URL value from its start: a safe literal start fixes the URL; otherwise the value starts with
// an expression, and whatever follows it must be the end of the value or begin with / ? or #.
func strictURLOK(items []sitem) bool {
	if strictNorm(items[0].lit) != "" {
		return strictPrefixOK(items[0].lit)
	}
	for i, it := range items {
		if !it.expr {
			continue
		}
		if i+1 == len(items) {
			return true
		}
		next := items[i+1]
		return !next.expr && next.lit != "" && strings.ContainsRune("/?#", rune(next.lit[0]))
	}
	return true
}

func strictNorm(prefix string) string {
	p := strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(html.UnescapeString(prefix))
	return strings.TrimLeftFunc(p, func(r rune) bool { return r <= 0x20 })
}

func strictPrefixOK(prefix string) bool {
	l := strings.ToLower(strictNorm(prefix))
	for _, ok := range []string{"/", "#", "?", "./", "../"} {
		if strings.HasPrefix(l, ok) {
			return true
		}
	}
	for _, s := range []string{"mailto:", "tel:"} {
		if strings.HasPrefix(l, s) {
			return true
		}
	}
	for _, s := range []string{"http://", "https://"} {
		if strings.HasPrefix(l, s) && strings.ContainsAny(l[len(s):], "/?#") && !strings.ContainsAny(l[len(s):len(s)+strings.IndexAny(l[len(s):], "/?#")], ":@") {
			return true
		}
	}
	return false
}
