package main

import "strings"

// literalSQL returns the text of a string or dollar-quoted token.
func literalSQL(t token) (string, bool) {
	switch t.kind {
	case tDollar:
		return t.text, true
	case tStr:
		s := t.text
		esc := s[0] == 'E' || s[0] == 'e'
		s = strings.TrimPrefix(strings.TrimPrefix(s, "E"), "e")
		s = strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		if esc {
			s = strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(s)
		}
		return s, true
	}
	return "", false
}

// executeIssues: in a body EXECUTE runs SQL, so its constant string is analyzed like any statement and anything else (format(), a
// concatenation, a variable) is unprovable and a finding. Outside a body EXECUTE names a prepared statement (breaks pooling).
func executeIssues(ts []token, body bool) []issue {
	if !body {
		return []issue{{ts[0].line, "EXECUTE of a prepared statement (breaks transaction pooling)", true}}
	}
	if len(ts) == 2 || len(ts) > 2 && ts[2].kind == tOther && ts[2].text == "," {
		if sql, ok := literalSQL(ts[1]); ok {
			is, lok := analyzeIn(sql, true)
			if !lok {
				is = append(is, issue{ts[0].line, "EXECUTE text cannot be tokenized; refusing to pass", false})
			}
			for i := range is {
				is[i].line = ts[0].line
			}
			return is
		}
	}
	return []issue{{ts[0].line, "PL/pgSQL EXECUTE of SQL that is not a constant string cannot be checked for session state", false}}
}
