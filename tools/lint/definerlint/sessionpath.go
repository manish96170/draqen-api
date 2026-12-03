package main

import "github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"

// Name resolution is only modelled for the default search_path, where an unqualified name is in public. Once a migration changes the
// search_path with SET (the only form checkForm accepts) the change is kept for the rest of the run, and an unqualified object name after it
// is a tool error: guessing the schema would attribute ALTER, GRANT and DROP to the wrong object.
var (
	pathSet bool
	nameErr string // set by qname for a name the lint cannot attribute
)

// sessionPath records a statement that changes the search_path.
func sessionPath(st sqlscan.Stmt) {
	if t := st.Toks; word(t, 0) == "set" && (word(t, 1) == "search_path" || word(t, 2) == "search_path") {
		pathSet = true
	}
}
