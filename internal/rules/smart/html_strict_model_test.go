package smart

import (
	"html"
	"strings"
)

// modes: t text, < after '<', g inside a tag, v before a value, q quoted value, u unquoted value.
type strictMachine struct {
	mode       byte
	word, attr string
	quote      byte
	items      []sitem // the quoted value so far: literal pieces and expressions, in order
	url        bool
	hasExpr    bool
	bad        bool
}

type sitem struct {
	expr bool
	lit  string
}

func (m *strictMachine) feed(s string) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch m.mode {
		case 't':
			if c == '<' {
				m.mode = '<'
			}
		case '<':
			m.mode, m.word = 't', ""
			if c == '<' {
				m.mode = '<'
			} else if isLetter(c) || c == '/' {
				m.mode, m.word = 'g', string(c)
			}
		case 'g':
			switch {
			case c == '>':
				m.mode = 't'
			case c == '=':
				m.mode, m.attr = 'v', strings.ToLower(m.word)
			case isHTMLSpace(c) || c == '/':
				m.word = ""
			default:
				m.word += string(c)
			}
		case 'v':
			switch {
			case c == '"' || c == '\'':
				m.mode, m.quote, m.items, m.hasExpr = 'q', c, []sitem{{}}, false
				m.url = urlAttrs[m.attr] || m.attr == "content"
			case c == '>':
				m.mode = 't'
			case !isHTMLSpace(c):
				m.mode = 'u'
			}
		case 'q':
			if c == m.quote {
				m.mode, m.word = 'g', ""
				m.bad = m.bad || m.url && m.hasExpr && !strictURLOK(m.items)
			} else {
				m.addByte(c)
			}
		case 'u':
			if c == '>' {
				m.mode = 't'
			} else if isHTMLSpace(c) {
				m.mode, m.word = 'g', ""
			}
		}
	}
}

func (m *strictMachine) addByte(c byte) {
	if last := &m.items[len(m.items)-1]; !last.expr {
		last.lit += string([]byte{c})
	} else {
		m.items = append(m.items, sitem{lit: string([]byte{c})})
	}
}

// finish judges a URL value still open at the end of the template as if it ended there.
func (m *strictMachine) finish() bool {
	open := m.mode == 'q' && m.url && m.hasExpr
	return !m.bad && (!open || strictURLOK(m.items))
}

func (m *strictMachine) placed(e *Expr) bool {
	if m.mode == 't' {
		return true
	}
	if m.mode != 'q' {
		return false
	}
	a := m.attr
	if strings.HasPrefix(a, "on") || a == "style" || a == "srcdoc" {
		return false
	}
	if m.url && (len(e.Filters) == 0 || e.Filters[len(e.Filters)-1].Name != "urlencode") {
		return false
	}
	m.items, m.hasExpr = append(m.items, sitem{expr: true}), true
	return true
}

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
