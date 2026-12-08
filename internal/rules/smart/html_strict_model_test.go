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
	prefix     string
	seen       bool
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
				m.mode, m.quote, m.prefix, m.seen = 'q', c, "", false
			case c == '>':
				m.mode = 't'
			case !isHTMLSpace(c):
				m.mode = 'u'
			}
		case 'q':
			if c == m.quote {
				m.mode, m.word = 'g', ""
			} else {
				m.prefix += string([]byte{c})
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
	if urlAttrs[a] || a == "content" {
		if len(e.Filters) == 0 || e.Filters[len(e.Filters)-1].Name != "urlencode" || !m.seen && !strictPrefixOK(m.prefix) {
			return false
		}
	}
	m.seen = true
	return true
}

func strictPrefixOK(prefix string) bool {
	p := strings.TrimLeftFunc(strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(html.UnescapeString(prefix)), func(r rune) bool { return r <= 0x20 })
	l := strings.ToLower(p)
	for _, ok := range []string{"", "/", "#", "?", "./", "../"} {
		if l == ok || ok != "" && strings.HasPrefix(l, ok) {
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
