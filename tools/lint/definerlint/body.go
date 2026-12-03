package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// bodyWords may not appear as words in the body of a function: DDL, dynamic SQL and privilege changes cannot be followed by this lint.
var bodyWords = []string{"execute", "create", "alter", "drop", "grant", "revoke", "truncate", "copy", "reset"}

// checkBody reads the body of CREATE FUNCTION or PROCEDURE: only SQL and PL/pgSQL, only a dollar-quoted body (a string body can hide escapes),
// lexed as SQL so that comments do not split a keyword. A body with a banned word is a dynamic-ddl finding; an unreadable one is an error.
func checkBody(rel string, st sqlscan.Stmt) (*finding, error) {
	t := st.Toks
	i := 1
	if seq(t[:min(len(t), 3)], "create", "or", "replace") {
		i = 3
	}
	if word(t, 0) != "create" || !oneOf(word(t, i), "function", "procedure") {
		return nil, nil
	}
	bad := func(msg string) error { return fmt.Errorf("%s:%d: %s", rel, st.Line, msg) }
	lang := ""
	for j := range t {
		if word(t, j) == "language" && j+1 < len(t) {
			lang = t[j+1].Text
		}
	}
	if lang != "sql" && lang != "plpgsql" {
		return nil, bad("function language must be sql or plpgsql")
	}
	bodies := 0
	for _, k := range t {
		if k.Kind != sqlscan.Dollar {
			continue
		}
		bodies++
		res, err := sqlscan.Scan(k.Text)
		if err != nil {
			return nil, bad("function body cannot be read: " + err.Error())
		}
		for _, s := range res.Stmts {
			for j := range s.Toks {
				if w := word(s.Toks, j); w == "set_config" && !appGUC(s.Toks, j) {
					return &finding{rel, st.Line, "dynamic-ddl", "function body calls set_config on something other than an app.* setting; it could change name resolution"}, nil
				}
				if oneOf(word(s.Toks, j), bodyWords...) || word(s.Toks, j) == "set" && oneOf(word(s.Toks, j+1), "search_path", "role", "session", "local") {
					return &finding{rel, st.Line, "dynamic-ddl", "function body uses " + word(s.Toks, j) + ", which cannot be checked; keep DDL and dynamic SQL out of functions"}, nil
				}
			}
		}
	}
	if bodies == 0 {
		return nil, bad("function body must be dollar-quoted ($tag$ ... $tag$)")
	}
	return nil, nil
}

// appGUC reports set_config('app.<name>', ...) at i: the request context GUCs of the contract are the only setting a body may change.
func appGUC(t tokens, i int) bool {
	return isPunct(t, i+1, "(") && i+2 < len(t) && t[i+2].Kind == sqlscan.String && strings.HasPrefix(t[i+2].Text, "app.")
}
