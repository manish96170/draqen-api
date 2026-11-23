package main

import (
	"fmt"
	"strings"
)

// parseError carries the file:line of the offending catalogue line.
type parseError struct {
	File string
	Line int
	Msg  string
}

func (e *parseError) Error() string { return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg) }

type record struct {
	line   int
	fields map[string]field
}

type field struct {
	line int
	raw  string
}

var required = []string{"type", "section", "emitter", "visibility", "webhook", "idempotency", "ordering", "store"}

var known = map[string]bool{
	"type": true, "section": true, "emitter": true, "emitter_inferred": true, "trigger": true,
	"payload": true, "updated_from": true, "visibility": true, "webhook": true, "notify_rule": true,
	"consumers_other": true, "idempotency": true, "ordering": true, "store": true, "retention": true,
	"enum_extensions": true, "sources": true,
}

// parseEvents reads the `events:` list of events.merged.yaml. Records start with
// `  - type: <json>`; every other record line is `    key: <json>`.
func parseEvents(file string, src []byte) ([]Event, error) {
	var recs []record
	inList, sections := false, 0
	for i, ln := range strings.Split(string(src), "\n") {
		n := i + 1
		switch {
		case ln == "" || strings.HasPrefix(ln, "#"):
		case !strings.HasPrefix(ln, " "):
			inList = ln == "events:"
			if inList {
				sections++
			}
			if sections > 1 && inList {
				return nil, &parseError{file, n, "duplicate events: section"}
			}
			if !inList && !strings.HasPrefix(ln, "catalog_version:") {
				return nil, &parseError{file, n, "unknown top-level section: " + ln}
			}
		case !inList:
		case strings.HasPrefix(ln, "  - type: "):
			recs = append(recs, record{line: n, fields: map[string]field{}})
			recs[len(recs)-1].fields["type"] = field{n, ln[len("  - type: "):]}
		case strings.HasPrefix(ln, "    ") && len(recs) > 0:
			k, v, ok := strings.Cut(strings.TrimSpace(ln), ": ")
			if !ok || !known[k] {
				return nil, &parseError{file, n, "unknown column or bad line format: " + strings.TrimSpace(ln)}
			}
			if prev, dup := recs[len(recs)-1].fields[k]; dup {
				return nil, &parseError{file, n, fmt.Sprintf("duplicate column %s (first at line %d)", k, prev.line)}
			}
			recs[len(recs)-1].fields[k] = field{n, v}
		default:
			return nil, &parseError{file, n, "unknown line format: " + strings.TrimSpace(ln)}
		}
	}
	if sections == 0 {
		return nil, &parseError{file, 1, "missing required events: section"}
	}
	if len(recs) == 0 {
		return nil, &parseError{file, 1, "events: section has no records"}
	}
	return decode(file, recs)
}
