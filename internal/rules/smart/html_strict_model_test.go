package smart

import "strings"

// modes: t text, < after '<', g inside a tag, v before a value, q quoted value, u unquoted value.
type strictMachine struct {
	mode       byte
	word, attr string
	quote      byte
	nwords     int  // words finished in this tag; the first is the tag name
	afterName  bool // an attribute name and whitespace were just read
	lastAttr   string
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
				m.mode, m.word, m.nwords, m.afterName = 'g', string(c), 0, false
			}
		case 'g':
			if c == '>' {
				m.mode = 't'
			} else {
				m.inTag(c)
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
				m.mode, m.word, m.nwords, m.afterName = 'g', "", 1, false
				m.bad = m.bad || m.url && m.hasExpr && !strictURLOK(m.items)
			} else {
				m.addByte(c)
			}
		case 'u':
			if c == '>' {
				m.mode = 't'
			} else if isHTMLSpace(c) {
				m.mode, m.word, m.nwords, m.afterName = 'g', "", 1, false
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

// inTag follows the HTML tag states for '=': it starts a value after an attribute name (also across whitespace), and
// is an ordinary name character when it begins an attribute name.
func (m *strictMachine) inTag(c byte) {
	switch {
	case c == '=' && m.word != "" && m.nwords > 0:
		m.mode, m.attr = 'v', strings.ToLower(m.word)
	case c == '=' && m.word == "" && m.afterName:
		m.mode, m.attr = 'v', m.lastAttr
	case isHTMLSpace(c) || c == '/':
		if m.word != "" {
			m.afterName, m.lastAttr = m.nwords > 0 && c != '/', strings.ToLower(m.word)
			m.nwords++
		} else if c == '/' {
			m.afterName = false
		}
		m.word = ""
	default:
		m.afterName = false
		m.word += string(c)
	}
}
