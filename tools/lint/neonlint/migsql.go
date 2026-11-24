package main

import "strings"

type hit struct {
	line int
	msg  string
}

const neonMsg = "Neon-only SQL in a migration (extension, schema or role specific to Neon)"

// migrationIssues flags SQL that exists only on Neon, so a migration cannot run on rds, rds-proxy or plain postgres. It works on tokens,
// so quoted identifiers ("neon".f()), mixed case and dollar-quoted bodies are seen, and comments and string text are not. Text that
// cannot be tokenized is a finding (refusing to pass).
func migrationIssues(src string) []hit {
	toks, ok := lex(src)
	var out []hit
	for i, t := range toks {
		switch {
		case t.kind == tDollar:
			for _, h := range migrationIssues(t.text) {
				out = append(out, hit{h.line + t.line - 1, h.msg})
			}
		case isIdent(t) && lname(t) == "neon" && i+1 < len(toks) && toks[i+1].text == "." && toks[i+1].kind == tOther,
			isIdent(t) && strings.HasPrefix(lname(t), "neon_"),
			isIdent(t) && lname(t) == "pg_session_jwt",
			t.kind == tWord && t.text == "extension" && extensionIs(toks[i+1:], "neon"):
			out = append(out, hit{t.line, neonMsg})
		}
	}
	if !ok {
		out = append(out, hit{1, "migration SQL cannot be tokenized (unterminated string, comment or quote); refusing to pass"})
	}
	return out
}

func extensionIs(ts []token, name string) bool {
	i := 0
	if isW(ts, 0, "if") && isW(ts, 1, "not") && isW(ts, 2, "exists") {
		i = 3
	}
	return i < len(ts) && isIdent(ts[i]) && lname(ts[i]) == name
}
