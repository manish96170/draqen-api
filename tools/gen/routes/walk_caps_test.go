package main

import (
	"fmt"
	"strings"
	"testing"
)

func schemaDoc(s any) map[string]any {
	return map[string]any{"components": map[string]any{"schemas": map[string]any{"S": s}}}
}

func TestNestedArraysCountTowardDepth(t *testing.T) {
	var inner any = map[string]any{"type": "string"}
	for i := 0; i < 1000; i++ {
		inner = []any{inner}
	}
	p := &Problems{}
	normaliseDoc("t.yaml", schemaDoc(map[string]any{"allOf": inner}), p)
	if len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "nested deeper than") {
		t.Errorf("%v", p.Errors)
	}
}

func pathsDoc(n int) map[string]any {
	paths := make(map[string]any, n)
	for i := 0; i < n; i++ {
		paths[fmt.Sprintf("k%d", i)] = map[string]any{}
	}
	return map[string]any{"paths": paths}
}

func TestManyInvalidKeysStopAtNodeCap(t *testing.T) {
	doc := pathsDoc(maxWalkNodes + 1000)
	p := &Problems{}
	got := allocOf(func() { normaliseDoc("t.yaml", doc, p) })
	if len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "more than") {
		t.Errorf("%d errors, first %v", len(p.Errors), p.Errors[:1])
	}
	if got > 1<<20 {
		t.Errorf("allocated %d bytes before the cap error", got)
	}
}

func TestErrorsAreCapped(t *testing.T) {
	doc := pathsDoc(100000)
	p := &Problems{}
	got := allocOf(func() { normaliseDoc("t.yaml", doc, p) })
	if len(p.Errors) != maxWalkErrs+1 || !strings.Contains(p.Errors[maxWalkErrs], "99900 more extension problems") {
		t.Errorf("%d errors, last %q", len(p.Errors), p.Errors[len(p.Errors)-1])
	}
	if got > 8<<20 {
		t.Errorf("allocated %d bytes", got)
	}
}

func TestOverDepthLocationIsDeterministic(t *testing.T) {
	schemas := map[string]any{}
	for i := 0; i < 20; i++ {
		var n any = map[string]any{"type": "string"}
		for d := 0; d < 150; d++ {
			n = map[string]any{"properties": map[string]any{"a": n}}
		}
		schemas[fmt.Sprintf("b%02d", i)] = n
	}
	doc := map[string]any{"components": map[string]any{"schemas": schemas}}
	var first string
	for i := 0; i < 30; i++ {
		p := &Problems{}
		normaliseDoc("t.yaml", doc, p)
		if len(p.Errors) != 1 {
			t.Fatalf("%v", p.Errors)
		}
		if i == 0 {
			first = p.Errors[0]
			if !strings.HasPrefix(first, "t.yaml components schemas b00 ") {
				t.Fatalf("not the first in sorted order: %.80s", first)
			}
		} else if p.Errors[0] != first {
			t.Fatalf("run %d differs", i)
		}
	}
}

func TestArrayElementsCountTowardNodeCap(t *testing.T) {
	list := make([]any, maxWalkNodes+10)
	for i := range list {
		list[i] = 1
	}
	p := &Problems{}
	normaliseDoc("t.yaml", schemaDoc(map[string]any{"allOf": list}), p)
	if len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "more than") {
		t.Errorf("%v", p.Errors)
	}
}
