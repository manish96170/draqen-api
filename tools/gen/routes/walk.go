package main

import (
	"strings"
)

const (
	maxWalkDepth = 100
	maxWalkNodes = 500000
)

// nameMaps are the keys whose value maps names (not keywords) to objects, so their direct keys are not extension candidates.
var nameMaps = map[string]bool{
	"properties": true, "patternProperties": true, "$defs": true, "definitions": true, "schemas": true,
	"responses": true, "parameters": true, "requestBodies": true, "headers": true,
	"securitySchemes": true, "links": true, "callbacks": true, "pathItems": true,
	"webhooks": true, "content": true, "encoding": true, "mapping": true, "variables": true, "scopes": true,
	"dependentSchemas": true,
}

// payloadKeys hold example payloads and defaults, never contract extensions.
var payloadKeys = map[string]bool{"example": true, "default": true, "const": true, "enum": true}

type kind int

const (
	kObject   kind = iota // an ordinary keyword object
	kNames                // a map of names to objects
	kExample              // an Example Object: its value is a payload
	kPaths                // the Paths Object
	kExamples             // a map of names to Example Objects
)

type walker struct {
	p     *Problems
	path  []string
	nodes int
	over  bool
}

func (w *walker) loc() string { return strings.Join(w.path, " ") }

// normaliseDoc validates every extension key of a document: operations, nested callbacks and webhooks, and components.
func normaliseDoc(file string, doc map[string]any, p *Problems) {
	w := &walker{p: p, path: []string{file}}
	w.walk(doc, kObject)
}

func (w *walker) tooBig() bool {
	if w.over {
		return true
	}
	w.nodes++
	if len(w.path) > maxWalkDepth || w.nodes > maxWalkNodes {
		w.over = true
		w.p.errf(w.loc(), "document is nested deeper than %d levels or has more than %d objects", maxWalkDepth, maxWalkNodes)
	}
	return w.over
}

func (w *walker) walk(node any, k kind) {
	switch t := node.(type) {
	case map[string]any:
		if w.tooBig() {
			return
		}
		w.object(t, k)
	case []any:
		for _, v := range t {
			w.walk(v, kObject)
		}
	}
}

func (w *walker) object(t map[string]any, k kind) {
	if k == kPaths {
		for key, v := range t {
			w.path = append(w.path, key)
			switch {
			case strings.HasPrefix(key, "/"):
				w.walk(v, kObject)
			case isExt(key):
				w.p.errf(w.loc(), "extensions are not allowed on the paths object")
			default:
				w.p.errf(w.loc(), "paths key must start with / or x-")
			}
			w.path = w.path[:len(w.path)-1]
		}
		return
	}
	if k == kNames || k == kExamples {
		child := kObject
		if k == kExamples {
			child = kExample
		}
		for key, v := range t {
			w.path = append(w.path, key)
			w.walk(v, child)
			w.path = w.path[:len(w.path)-1]
		}
		return
	}
	normalise(t, w.loc, w.p)
	for key, v := range t {
		child := kObject
		switch {
		case isExt(key), payloadKeys[key], k == kExample && (key == "value" || key == "externalValue"):
			continue
		case key == "paths":
			child = kPaths
		case key == "examples":
			if _, isMap := v.(map[string]any); !isMap {
				continue
			}
			child = kExamples
		case nameMaps[key]:
			child = kNames
		}
		w.path = append(w.path, key)
		w.walk(v, child)
		w.path = w.path[:len(w.path)-1]
	}
}
