package main

import "strings"

type issue struct {
	line int
	msg  string
	weak bool // prose-like prefix (LISTEN, LOAD, ...): only a finding where the text reaches an SQL execution sink
}

func isIdent(t token) bool { return t.kind == tWord || t.kind == tQuote }

func lname(t token) string { return strings.ToLower(t.text) }

func isW(ts []token, i int, w string) bool {
	return i < len(ts) && ts[i].kind == tWord && ts[i].text == w
}

// analyze classifies every statement of one SQL text. Dollar-quoted text is code (analyzed as a PL/pgSQL body) only after DO or CREATE
// (function, procedure, trigger); anywhere else, such as SELECT $$...$$, it is data. ok is false when the text cannot be tokenized.
func analyze(src string) (out []issue, ok bool) { return analyzeIn(src, false) }

func analyzeIn(src string, body bool) (out []issue, ok bool) {
	toks, ok := lex(src)
	for _, st := range splitStatements(toks) {
		for _, t := range st {
			if t.kind == tDollar && isWordIn(st[0], "do", "create") {
				inner, iok := analyzeIn(t.text, true)
				ok = ok && iok
				out = append(out, shift(inner, t.line)...)
			}
		}
		out = append(out, statement(st, body)...)
	}
	return out, ok
}

func splitStatements(toks []token) (out [][]token) {
	var st []token
	for _, t := range toks {
		if t.kind == tOther && t.text == ";" {
			out, st = append(out, st), nil
		} else {
			st = append(st, t)
		}
	}
	return append(out, st)
}

// bodyStart skips what precedes the statement proper inside PL/pgSQL (BEGIN, IF ... THEN, ELSE, LOOP).
func bodyStart(ts []token) []token {
	for len(ts) > 1 && ts[0].kind == tWord && leadingNoise[ts[0].text] {
		ts = ts[1:]
	}
	for i := len(ts) - 2; i > 0; i-- {
		if ts[i].kind == tWord && leadingNoise[ts[i].text] {
			return ts[i+1:]
		}
	}
	return ts
}

func shift(is []issue, line int) []issue {
	for i := range is {
		is[i].line += line - 1
	}
	return is
}

var leadingNoise = map[string]bool{"begin": true, "then": true, "else": true, "loop": true, "declare": true, "do": true}

// statement checks one statement. In a PL/pgSQL body the statement starts after the last THEN/ELSE/LOOP/BEGIN, and EXECUTE is followed:
// a constant string is analyzed as SQL, anything else is unprovable.
func statement(ts []token, body bool) []issue {
	if body {
		ts = bodyStart(ts)
	}
	if len(ts) == 0 {
		return nil
	}
	out := verbs(ts)
	if isW(ts, 0, "execute") {
		out = append(out, executeIssues(ts, body)...)
	} else if !body {
		out = append(out, shape(ts)...)
	}
	return append(out, calls(ts)...)
}

func verbs(ts []token) []issue {
	var out []issue
	add := func(msg string, weak bool) { out = append(out, issue{ts[0].line, msg, weak}) }
	w := ts[0].text
	switch {
	case ts[0].kind != tWord:
	case w == "set" && sessionSet(ts):
		add("session-level SET (use SET LOCAL or set_config(..., true) inside the transaction)", len(ts) == 1)
	case w == "alter" && len(ts) > 2 && isWordIn(ts[1], "role", "user", "group", "database", "system") && hasWord(ts, "set", "reset"):
		add("ALTER ROLE/DATABASE/SYSTEM ... SET changes defaults for every pooled client", false)
	case w == "reset":
		add("RESET touches session state", true)
	case w == "listen" || w == "unlisten" || w == "notify":
		add("LISTEN/UNLISTEN/NOTIFY needs a session (no transaction pooling)", true)
	case w == "load":
		add("LOAD is session state", true)
	case w == "prepare" || w == "deallocate":
		add("named prepared statement (breaks transaction pooling)", true)
	case w == "discard":
		add("DISCARD touches session state", true)
	case hasSeq(ts, "with", "hold"):
		add("WITH HOLD cursor outlives the transaction", false)
	case w == "create" && isTempTable(ts) && !hasSeq(ts, "on", "commit", "drop"):
		add("temp table without ON COMMIT DROP outlives the transaction", false)
	}
	return out
}

func isWordIn(t token, ws ...string) bool {
	for _, w := range ws {
		if t.kind == tWord && t.text == w {
			return true
		}
	}
	return false
}

func hasWord(ts []token, ws ...string) bool {
	for _, t := range ts {
		if isWordIn(t, ws...) {
			return true
		}
	}
	return false
}

func hasSeq(ts []token, seq ...string) bool {
	for i := range ts {
		ok := true
		for j, w := range seq {
			ok = ok && isW(ts, i+j, w)
		}
		if ok {
			return true
		}
	}
	return false
}

func isTempTable(ts []token) bool {
	for i := 1; i < len(ts) && i < 4; i++ {
		if isWordIn(ts[i], "temp", "temporary") {
			return hasWord(ts[i:], "table")
		}
	}
	return false
}

// sessionSet: SET LOCAL / SET TRANSACTION / SET CONSTRAINTS are transaction-scoped; every other SET shape (SET SESSION, SET SCHEMA,
// SET ROLE, SET TIME ZONE, a quoted or dotted name followed by = or TO, a bare "SET " fragment) is session state.
func sessionSet(ts []token) bool {
	if len(ts) == 1 {
		return true
	}
	if isWordIn(ts[1], "local", "transaction", "constraints") {
		return false
	}
	if isWordIn(ts[1], "session", "role", "schema", "names", "xml") || isW(ts, 1, "time") && isW(ts, 2, "zone") {
		return true
	}
	i := 1
	for i+2 < len(ts) && isIdent(ts[i]) && ts[i+1].text == "." && ts[i+1].kind == tOther {
		i += 2
	}
	return i+1 < len(ts) && isIdent(ts[i]) && (ts[i+1].kind == tOther && ts[i+1].text == "=" || isW(ts, i+1, "to"))
}
