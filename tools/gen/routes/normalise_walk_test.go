package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func docErrors(doc string) []string {
	p := &Problems{}
	parseDoc("t.yaml", []byte(doc), "/v1", p)
	return p.Errors
}

const walkHead = "openapi: 3.1.0\nservers: [{url: /v1}]\n"

func TestPathsObjectExtensionsAreRejected(t *testing.T) {
	for body, want := range map[string]string{
		"  x-internal: 'true'":    "not allowed on the paths object",
		"  x-permission: old":     "not allowed on the paths object",
		"  X-Internal: true":      "not allowed on the paths object",
		"  nonsense: {}":          "must start with /",
		"  /a: {x-internal: 'y'}": "must be a boolean",
	} {
		if errs := docErrors(walkHead + "paths:\n" + body + "\n"); !hasMsg(errs, want) {
			t.Errorf("%q: %v", body, errs)
		}
	}
}

func TestExampleObjectsAreWalkedButPayloadsAreNot(t *testing.T) {
	bad := map[string]string{
		"components examples": "components:\n  examples:\n    E: {summary: s, x-internal: 'true', value: {x-permission: ok}}\n",
		"media type examples": "components:\n  responses:\n    R:\n      description: r\n      content:\n        application/json:\n          examples:\n            E: {x-permission: old, value: 1}\n",
		"parameter examples":  "components:\n  parameters:\n    P:\n      name: p\n      in: query\n      examples:\n        E: {x-rate-cost: 5}\n",
	}
	for name, doc := range bad {
		if errs := docErrors(walkHead + "paths: {}\n" + doc); len(errs) != 1 {
			t.Errorf("%s: want exactly one error (payload value ignored), got %v", name, errs)
		}
	}
	ok := "components:\n  examples:\n    E: {summary: s, value: {x-permission: payload, x-internal: 'str'}, externalValue: 'x'}\n" +
		"  schemas:\n    S:\n      type: object\n      example: {x-permission: a}\n      default: {x-internal: str}\n      examples: [{x-permission: a}]\n      enum: [{x-internal: a}]\n"
	if errs := docErrors(walkHead + "paths: {}\n" + ok); len(errs) > 0 {
		t.Errorf("payloads must be skipped: %v", errs)
	}
}

func TestPropertyNamesAreNotExtensions(t *testing.T) {
	names := "components:\n  schemas:\n    S:\n      type: object\n      properties:\n        example: {type: string}\n        default: {type: string}\n        x-foo: {type: string}\n        examples: {type: string}\n"
	if errs := docErrors(walkHead + "paths: {}\n" + names); len(errs) > 0 {
		t.Errorf("property names flagged: %v", errs)
	}
	inner := strings.Replace(names, "example: {type: string}", "example: {type: string, x-internal: 'no'}", 1)
	if errs := docErrors(walkHead + "paths: {}\n" + inner); !hasMsg(errs, "must be a boolean") {
		t.Errorf("extension inside a property named example missed: %v", errs)
	}
}

func TestFilterMustBeNonEmpty(t *testing.T) {
	for _, v := range []string{`""`, `"   "`, `"\t"`} {
		if _, p := parseOne(t, "x-draqen-filter: "+v); !hasMsg(p.Errors, "x-draqen-filter must be a non-empty string") {
			t.Errorf("%s accepted: %v", v, p.Errors)
		}
	}
}

func nested(depth int) map[string]any {
	n := map[string]any{"type": "string"}
	for i := 0; i < depth; i++ {
		n = map[string]any{"type": "object", "properties": map[string]any{"a": n}}
	}
	return n
}

func allocOf(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func TestWalkIsBoundedAndCapsDepth(t *testing.T) {
	deep := map[string]any{"components": map[string]any{"schemas": map[string]any{"S": nested(9990)}}}
	p := &Problems{}
	if got := allocOf(func() { normaliseDoc("t.yaml", deep, p) }); got > 8<<20 {
		t.Errorf("deep walk allocated %d bytes", got)
	}
	if !hasMsg(p.Errors, "nested deeper than") || len(p.Errors) != 1 {
		t.Errorf("want one depth error: %d %v", len(p.Errors), p.Errors)
	}
	schemas := map[string]any{}
	for i := 0; i < 10000; i++ {
		schemas[fmt.Sprintf("S%d", i)] = nested(3)
	}
	wide := map[string]any{"components": map[string]any{"schemas": schemas}}
	p = &Problems{}
	if got := allocOf(func() { normaliseDoc("t.yaml", wide, p) }); got > 8<<20 {
		t.Errorf("wide walk allocated %d bytes", got)
	}
	if len(p.Errors) > 0 {
		t.Errorf("wide doc rejected: %v", p.Errors[:1])
	}
}

func TestWalkCapsObjectCount(t *testing.T) {
	schemas := map[string]any{}
	for i := 0; i < maxWalkNodes/3+1000; i++ {
		schemas[fmt.Sprintf("S%d", i)] = map[string]any{"properties": map[string]any{"a": map[string]any{}}}
	}
	p := &Problems{}
	normaliseDoc("t.yaml", map[string]any{"components": map[string]any{"schemas": schemas}}, p)
	if !hasMsg(p.Errors, "more than") {
		t.Errorf("no cap error: %d errors", len(p.Errors))
	}
}
