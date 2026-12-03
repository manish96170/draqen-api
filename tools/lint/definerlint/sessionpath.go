package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// Name resolution is only modelled for the default search_path, where an unqualified name is in public. Once a migration changes the
// search_path (SET, SET LOCAL, set_config, ALTER ROLE or DATABASE ... SET) the change is kept for the rest of the run, and an unqualified
// object name after it is a tool error: guessing the schema would attribute ALTER, GRANT and DROP to the wrong object.
var (
	pathSet bool
	nameErr string // set by qname for a name the lint cannot attribute
)

// sessionPath records a statement that changes the search_path, and refuses the DDL whose effect on later statements it cannot follow.
func sessionPath(rel string, st sqlscan.Stmt) error {
	t := st.Toks
	switch {
	case word(t, 0) == "alter" && word(t, 1) == "default" && word(t, 2) == "privileges":
		return fmt.Errorf("%s:%d: ALTER DEFAULT PRIVILEGES cannot be analysed (it grants on objects created later); grant explicitly", rel, st.Line)
	case word(t, 0) == "set" && (word(t, 1) == "search_path" || word(t, 2) == "search_path"),
		word(t, 0) == "alter" && (has(t, "search_path")) && !kindWord(word(t, 1)):
		pathSet = true
	case word(t, 0) != "create" && word(t, 0) != "alter":
		for _, k := range t {
			if k.Kind == sqlscan.String && strings.EqualFold(k.Text, "search_path") && has(t, "set_config") {
				pathSet = true
			}
		}
	}
	return nil
}
