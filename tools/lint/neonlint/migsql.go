package main

import "strings"

type hit struct {
	line int
	msg  string
}

const neonMsg = "Neon-only SQL in a migration (extension, schema or role specific to Neon)"

// migrationIssues flags SQL that exists only on Neon, so a migration cannot run on rds, rds-proxy or plain postgres. It works on tokens,
// so quoted identifiers ("neon".f()), mixed case and PL/pgSQL bodies (after DO or CREATE) are seen, and comments and data strings are
// not. A constant EXECUTE string is checked as SQL; any other EXECUTE, text that cannot be tokenized and statements that cannot be
// classified (shape) are findings (refusing to pass).
func migrationIssues(src string) []hit { return migIn(src, false) }

func migIn(src string, body bool) []hit {
	toks, ok := lex(src)
	var out []hit
	for _, st := range splitStatements(toks) {
		out = append(out, migStatement(st, body)...)
	}
	if !ok {
		out = append(out, hit{1, "migration SQL cannot be tokenized (unterminated string, comment or quote); refusing to pass"})
	}
	return out
}

func migStatement(st []token, body bool) (out []hit) {
	if body {
		st = bodyStart(st)
	}
	if len(st) == 0 {
		return nil
	}
	if !body {
		for _, is := range shape(st) {
			out = append(out, hit{is.line, is.msg})
		}
	}
	if isW(st, 0, "execute") {
		if len(st) >= 2 && body {
			if sql, ok := literalSQL(st[1]); ok && (len(st) == 2 || st[2].text == ",") {
				for _, h := range migIn(sql, true) {
					out = append(out, hit{st[0].line, h.msg})
				}
				return out
			}
		}
		return append(out, hit{st[0].line, "EXECUTE of SQL that is not a constant string cannot be checked for Neon-only SQL"})
	}
	for i, t := range st {
		switch {
		case t.kind == tDollar && isWordIn(st[0], "do", "create"):
			for _, h := range migIn(t.text, true) {
				out = append(out, hit{h.line + t.line - 1, h.msg})
			}
		case isIdent(t) && lname(t) == "neon" && i+1 < len(st) && st[i+1].text == "." && st[i+1].kind == tOther,
			isIdent(t) && strings.HasPrefix(lname(t), "neon_"),
			isIdent(t) && lname(t) == "pg_session_jwt",
			t.kind == tWord && t.text == "extension" && extensionIs(st[i+1:], "neon"):
			out = append(out, hit{t.line, neonMsg})
		}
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
