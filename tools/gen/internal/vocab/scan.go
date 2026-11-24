package vocab

import (
	"fmt"
	"strings"
)

// Spec describes the shape of one merged catalogue file.
type Spec struct {
	Inline   []string        // top-level `key: value` lines that are allowed
	Blocks   []string        // top-level `key:` sections that are allowed
	Required []string        // sections that must appear
	Records  string          // block holding `  - <KeyColumn>: ...` records
	KeyCol   string          // first column of a record
	Rows     string          // block holding one JSON object per `  - ` line
	Columns  map[string]bool // allowed record columns
}

// Scanned is the structural result of Scan.
type Scanned struct {
	Records []Record
	Rows    []Field
}

// Scan splits a merged catalogue into records without interpreting values. It rejects an unknown or duplicate top-level
// section, an unknown column, a duplicate column and any line it cannot classify, identically for every catalogue.
func Scan(file string, src []byte, sp Spec) (Scanned, error) {
	var out Scanned
	section, seen := "", map[string]int{}
	prefix := "  - " + sp.KeyCol + ": "
	for i, ln := range strings.Split(string(src), "\n") {
		n := i + 1
		switch {
		case ln == "" || strings.HasPrefix(ln, "#"):
		case !strings.HasPrefix(ln, " "):
			name, inline := strings.CutSuffix(ln, ":")
			if !inline {
				key, _, _ := strings.Cut(ln, ":")
				if !contains(sp.Inline, key) || !strings.Contains(ln, ": ") {
					return out, &ParseError{file, n, "unknown top-level section: " + ln}
				}
				if first, dup := seen[key]; dup {
					return out, &ParseError{file, n, fmt.Sprintf("duplicate %s (first at line %d)", key, first)}
				}
				seen[key], section = n, ""
				continue
			}
			if !contains(sp.Blocks, name) {
				return out, &ParseError{file, n, "unknown top-level section: " + ln}
			}
			if first, dup := seen[name]; dup {
				return out, &ParseError{file, n, fmt.Sprintf("duplicate %s: section (first at line %d)", name, first)}
			}
			seen[name], section = n, name
		case section == sp.Rows && sp.Rows != "":
			out.Rows = append(out.Rows, Field{n, strings.TrimPrefix(ln, "  - ")})
		case section != sp.Records:
		case strings.HasPrefix(ln, prefix):
			out.Records = append(out.Records, Record{Line: n, Fields: map[string]Field{sp.KeyCol: {n, ln[len(prefix):]}}})
		case strings.HasPrefix(ln, "    ") && len(out.Records) > 0:
			k, v, ok := strings.Cut(strings.TrimSpace(ln), ": ")
			if !ok || !sp.Columns[k] {
				return out, &ParseError{file, n, "unknown column or bad line format: " + strings.TrimSpace(ln)}
			}
			last := out.Records[len(out.Records)-1]
			if prev, dup := last.Fields[k]; dup {
				return out, &ParseError{file, n, fmt.Sprintf("duplicate column %s (first at line %d)", k, prev.Line)}
			}
			last.Fields[k] = Field{n, v}
		default:
			return out, &ParseError{file, n, "unknown line format: " + strings.TrimSpace(ln)}
		}
	}
	for _, req := range sp.Required {
		if _, ok := seen[req]; !ok {
			return out, &ParseError{file, 1, "missing required " + req + ": section"}
		}
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
