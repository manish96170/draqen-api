package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Event is one catalogue event as read from events.merged.yaml.
type Event struct {
	Type, Section, Emitter, Visibility string
	Webhook, Idempotency, Ordering     string
	Store                              string
}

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
	inList := false
	for i, ln := range strings.Split(string(src), "\n") {
		n := i + 1
		switch {
		case ln == "" || strings.HasPrefix(ln, "#"):
		case !strings.HasPrefix(ln, " "):
			inList = ln == "events:"
		case !inList:
		case strings.HasPrefix(ln, "  - type: "):
			recs = append(recs, record{line: n, fields: map[string]field{}})
			recs[len(recs)-1].fields["type"] = field{n, ln[len("  - type: "):]}
		case strings.HasPrefix(ln, "    ") && len(recs) > 0:
			k, v, ok := strings.Cut(strings.TrimSpace(ln), ": ")
			if !ok || !known[k] {
				return nil, &parseError{file, n, "unknown column or bad line format: " + strings.TrimSpace(ln)}
			}
			recs[len(recs)-1].fields[k] = field{n, v}
		default:
			return nil, &parseError{file, n, "unknown line format: " + strings.TrimSpace(ln)}
		}
	}
	return decode(file, recs)
}

func decode(file string, recs []record) ([]Event, error) {
	seen := map[string]int{}
	out := make([]Event, 0, len(recs))
	for _, r := range recs {
		vals := map[string]string{}
		for _, k := range required {
			f, ok := r.fields[k]
			if !ok {
				return nil, &parseError{file, r.line, "event record is missing column " + k}
			}
			dec := json.NewDecoder(bytes.NewReader([]byte(f.raw)))
			var s *string
			if err := dec.Decode(&s); err != nil || dec.More() {
				return nil, &parseError{file, f.line, "column " + k + " is not a JSON string"}
			}
			if s != nil {
				vals[k] = *s
			}
		}
		t := vals["type"]
		if t == "" {
			return nil, &parseError{file, r.line, "empty event type"}
		}
		if first, dup := seen[t]; dup {
			return nil, &parseError{file, r.line, fmt.Sprintf("duplicate event %q (first at line %d)", t, first)}
		}
		seen[t] = r.line
		out = append(out, Event{t, vals["section"], vals["emitter"], vals["visibility"],
			vals["webhook"], vals["idempotency"], vals["ordering"], vals["store"]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}
