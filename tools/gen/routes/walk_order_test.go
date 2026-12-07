package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestKeptErrorsAreTheSameOnEveryRun(t *testing.T) {
	doc := pathsDoc(400)
	bad := map[string]any{}
	for i := 0; i < 250; i++ {
		bad[fmt.Sprintf("x-bad%03d", i)] = 1
	}
	doc["components"] = map[string]any{"schemas": map[string]any{"S": bad}}
	var first []string
	for i := 0; i < 30; i++ {
		p := &Problems{}
		normaliseDoc("t.yaml", doc, p)
		if len(p.Errors) != maxWalkErrs+1 {
			t.Fatalf("%d errors", len(p.Errors))
		}
		if i == 0 {
			first = p.Errors
		} else if !reflect.DeepEqual(first, p.Errors) {
			t.Fatalf("run %d kept different errors", i)
		}
	}
	if !strings.Contains(first[0], "x-bad000") || !strings.Contains(first[maxWalkErrs-1], "x-bad099") {
		t.Errorf("not the sorted-first problems: %q ... %q", first[0], first[maxWalkErrs-1])
	}
}

func TestCapErrorStopsValidatingTheDocument(t *testing.T) {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\nservers: [{url: /v1}]\npaths:\n")
	for i := 0; i < 1200; i++ {
		fmt.Fprintf(&b, "  /p%d:\n    get:\n      operationId: op%d\n      x-mystery: 1\n", i, i)
	}
	b.WriteString("components:\n  schemas:\n    S: ")
	b.WriteString(strings.Repeat("{properties: {a: ", 150) + "{}" + strings.Repeat("}}", 150) + "\n")
	p := &Problems{}
	es := parseDoc("t.yaml", []byte(b.String()), "/v1", p)
	if len(es) != 0 || len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "nested deeper than") {
		t.Errorf("%d entries, %d errors, first %.100v", len(es), len(p.Errors), p.Errors)
	}
}
