package segment

import (
	"encoding/json"
	"strings"
	"testing"
)

var bothModes = []Mode{Plain, XML}

func sources(ex *Extraction) []string {
	out := make([]string, len(ex.Blocks))
	for i, b := range ex.Blocks {
		out[i] = b.Source
	}
	return out
}

// mapText applies f to the text between tokens and keeps every token as it is.
func mapText(src string, f func(string) string) string {
	toks, _ := Scan(src)
	var sb strings.Builder
	pos := 0
	for _, t := range toks {
		sb.WriteString(f(src[pos:t.Start]))
		sb.WriteString(src[t.Start:t.End])
		pos = t.End
	}
	sb.WriteString(f(src[pos:]))
	return sb.String()
}

func mustExtract(t testing.TB, doc string, o Options) *Extraction {
	t.Helper()
	ex, err := Extract([]byte(doc), o)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return ex
}

func mustRebuild(t testing.TB, ex *Extraction, tr []string) string {
	t.Helper()
	out, err := Rebuild(ex, tr)
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	return string(out)
}

func code(err error) string {
	switch e := err.(type) {
	case *Error:
		return e.Code
	case *ValidationError:
		return e.Problems[0].Code
	}
	return ""
}

func decode(t testing.TB, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// skeleton keeps the shape of a document: node types, attributes and marks, with the text of text nodes dropped.
func skeleton(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if k == "text" && x["type"] == "text" {
				e = "T"
			}
			out[k] = skeleton(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = skeleton(e)
		}
		return out
	}
	return v
}
