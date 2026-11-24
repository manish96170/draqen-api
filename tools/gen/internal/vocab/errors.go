package vocab

import "fmt"

// ParseError carries the file:line of the offending catalogue line.
type ParseError struct {
	File string
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg) }

// Record is one `  - key: value` list item with its `    key: value` columns.
type Record struct {
	Line   int
	Fields map[string]Field
}

// Field is the raw (JSON) text of one column and its line.
type Field struct {
	Line int
	Raw  string
}
