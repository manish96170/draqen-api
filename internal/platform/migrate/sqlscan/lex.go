package sqlscan

import (
	"errors"
	"strings"
)

func identStart(c byte) bool {
	return c == '_' || c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func identPart(c byte) bool { return identStart(c) || c >= '0' && c <= '9' || c == '$' }

func (s *scanner) lineComment() error {
	j := s.i
	for j < len(s.src) && s.src[j] != '\n' {
		j++
	}
	body := strings.TrimSpace(s.src[s.i+2 : j])
	if strings.HasPrefix(body, "+") {
		if s.lineTok {
			return errors.New("marker comment must stand on its own line")
		}
		if len(s.cur) > 0 {
			return errors.New("marker comment inside a statement")
		}
		key, val := strings.TrimPrefix(body, "+"), ""
		if k := strings.IndexAny(key, ": "); k >= 0 {
			key, val = key[:k], strings.TrimLeft(key[k:], ": ")
		}
		m := Marker{Line: s.line, Key: strings.ToLower(key), Val: strings.TrimSpace(val), Stmts: len(s.res.Stmts)}
		s.res.Markers = append(s.res.Markers, m)
		if m.Key == "goose" {
			switch strings.ToLower(m.Val) {
			case "up":
				s.section = "up"
			case "down":
				s.section = "down"
			}
		}
	}
	s.i = j
	return nil
}

func (s *scanner) blockComment() error {
	depth, j := 0, s.i
	for j < len(s.src) {
		switch {
		case strings.HasPrefix(s.src[j:], "/*"):
			depth++
			j += 2
		case strings.HasPrefix(s.src[j:], "*/"):
			depth--
			j += 2
			if depth == 0 {
				s.i = j
				return nil
			}
		default:
			if s.src[j] == '\n' {
				s.line++
				s.lineTok = false
			}
			j++
		}
	}
	return errors.New("unterminated block comment")
}

// quoted reads a '...' string or "..." identifier starting at the quote; backslash escapes apply only to E strings.
func (s *scanner) quoted(q byte, k Kind, esc bool, from int) error {
	var b strings.Builder
	line := s.line
	for j := from + 1; j < len(s.src); j++ {
		c := s.src[j]
		switch {
		case c == '\\' && esc && j+1 < len(s.src):
			b.WriteByte(c)
			j++
			b.WriteByte(s.src[j])
			continue
		case c == q && j+1 < len(s.src) && s.src[j+1] == q:
			b.WriteByte(q)
			j++
			continue
		case c == q:
			s.addTok(k, b.String(), line, j+1)
			return nil
		}
		if c == '\n' {
			s.line++
		}
		b.WriteByte(c)
	}
	return errors.New("unterminated quoted string or identifier")
}

func (s *scanner) addTok(k Kind, text string, line, next int) {
	if len(s.cur) == 0 {
		s.start = s.i
	}
	s.cur = append(s.cur, Token{Kind: k, Text: text, Line: line, Pos: s.i})
	s.lineTok, s.i = true, next
}

func (s *scanner) word() error {
	j := s.i
	for j < len(s.src) && identPart(s.src[j]) {
		j++
	}
	w := s.src[s.i:j]
	lw := strings.ToLower(w)
	if j < len(s.src) && s.src[j] == '\'' && len(w) == 1 && strings.Contains("ebxn", lw) {
		return s.quoted('\'', String, lw == "e", j)
	}
	if n := len(s.cur); lw == "atomic" && n > 0 && s.cur[n-1].Is("begin") {
		return errors.New("BEGIN ATOMIC bodies are not supported")
	}
	if lw == "u" && strings.HasPrefix(s.src[j:], "&\"") {
		return errors.New("unicode-escape (U&\"...\") identifiers are not supported")
	}
	s.add(Word, lw, j)
	return nil
}

func (s *scanner) dollar() error {
	j := s.i + 1
	for j < len(s.src) && (identPart(s.src[j]) && s.src[j] != '$') {
		j++
	}
	if j < len(s.src) && s.src[j] == '$' && (j == s.i+1 || (s.src[s.i+1] < '0' || s.src[s.i+1] > '9')) {
		tag := s.src[s.i : j+1]
		end := strings.Index(s.src[j+1:], tag)
		if end < 0 {
			return errors.New("unterminated dollar-quoted string")
		}
		body := s.src[j+1 : j+1+end]
		s.line += strings.Count(body, "\n")
		s.addTok(Dollar, body, s.line-strings.Count(body, "\n"), j+1+end+len(tag))
		return nil
	}
	s.add(Punct, "$", s.i+1)
	return nil
}
