package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// defSchema is the schema an unqualified name resolves to: the first real schema of the search_path a migration has set, else public.
var defSchema = "public"

// pathLocal: the last SET was SET LOCAL, which ends with its file.
var pathLocal bool

// sessionPath follows SET [SESSION|LOCAL] search_path, RESET search_path and set_config('search_path', ...) between statements. A value it
// cannot read is an error: guessing public would attribute ALTER, GRANT and DROP to the wrong object.
func sessionPath(rel string, st sqlscan.Stmt) error {
	t := st.Toks
	i := 1
	switch {
	case word(t, 0) == "reset" && word(t, 1) == "search_path" || word(t, 0) == "reset" && word(t, 1) == "all":
		defSchema = "public"
		return nil
	case word(t, 0) != "set":
		for _, k := range t {
			if k.Kind == sqlscan.String && strings.EqualFold(k.Text, "search_path") && has(t, "set_config") {
				return fmt.Errorf("%s:%d: set_config('search_path', ...) cannot be analysed; use SET search_path", rel, st.Line)
			}
		}
		return nil
	}
	if w := word(t, i); w == "session" || w == "local" {
		i, pathLocal = i+1, w == "local"
	}
	if word(t, i) != "search_path" {
		return nil
	}
	sp := searchPath(t, i+1)
	defSchema = "public"
	for _, p := range sp {
		switch {
		case strings.HasPrefix(p, "<"):
			return fmt.Errorf("%s:%d: search_path value cannot be read", rel, st.Line)
		case p != "pg_catalog" && p != "pg_temp" && p != "$user" && p != "":
			defSchema = p
			return nil
		}
	}
	return nil
}
