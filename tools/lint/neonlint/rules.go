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

// analyze classifies every statement of one SQL text (including dollar-quoted bodies). ok is false when the text cannot be tokenized.
func analyze(src string) (out []issue, ok bool) {
	toks, ok := lex(src)
	var st []token
	flush := func() {
		out = append(out, statement(st)...)
		st = nil
	}
	for _, t := range toks {
		switch {
		case t.kind == tOther && t.text == ";":
			flush()
		case t.kind == tDollar:
			inner, iok := analyze(t.text)
			ok = ok && iok
			for _, is := range inner {
				is.line += t.line - 1
				out = append(out, is)
			}
			st = append(st, t)
		default:
			st = append(st, t)
		}
	}
	flush()
	return out, ok
}

var leadingNoise = map[string]bool{"begin": true, "then": true, "else": true, "loop": true, "declare": true, "do": true}

func statement(ts []token) []issue {
	for len(ts) > 1 && ts[0].kind == tWord && leadingNoise[ts[0].text] {
		ts = ts[1:]
	}
	if len(ts) == 0 {
		return nil
	}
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
	return append(out, calls(ts)...)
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
