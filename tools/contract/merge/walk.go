package merge

import "strings"

// pos is a position in an OpenAPI 3.1 document. The table below is the one place that says where references and path items can be
// and where the content is payload (extensions, example, examples[*].value, default, enum, const, runtime expressions). Everything
// that reads the structure walks it with walk, so a $ref that is only data is never taken for a reference.
type pos int

const (
	kNone pos = iota
	kRoot
	kPaths
	kWebhooks
	kPathItem
	kOperation
	kParameter
	kRequestBody
	kResponses
	kResponse
	kMediaType
	kEncoding
	kHeader
	kSchema
	kExample
	kLink
	kCallback
	kComponents
	kDiscriminator
	kInfo
	kContact
	kLicense
	kTag
	kExternalDocs
)

// edge is the child at one key. A named edge is a map from any name to children of that pos; a list value is read element by element.
type edge struct {
	k     pos
	named bool
}

// spec lists the keys that lead to children. Keys that are not listed are payload. rest is the pos of every other key that is not
// $ref and, when ext is set, does not start with x- (Paths, Responses and Callback objects allow extensions next to their names).
type spec struct {
	keys map[string]edge
	rest pos
	ext  bool
}

func one(k pos) edge   { return edge{k: k} }
func named(k pos) edge { return edge{k: k, named: true} }

var specs = map[pos]spec{
	kRoot: {keys: map[string]edge{"paths": one(kPaths), "webhooks": one(kWebhooks), "components": one(kComponents),
		"info": one(kInfo), "externalDocs": one(kExternalDocs), "tags": one(kTag)}},
	kInfo:        {keys: map[string]edge{"contact": one(kContact), "license": one(kLicense)}},
	kTag:         {keys: map[string]edge{"externalDocs": one(kExternalDocs)}},
	kPaths:       {rest: kPathItem, ext: true},
	kWebhooks:    {rest: kPathItem},
	kCallback:    {rest: kPathItem, ext: true},
	kResponses:   {rest: kResponse, ext: true},
	kPathItem:    {keys: operationEdges()},
	kOperation:   {keys: map[string]edge{"parameters": one(kParameter), "requestBody": one(kRequestBody), "responses": one(kResponses), "callbacks": named(kCallback), "externalDocs": one(kExternalDocs)}},
	kParameter:   {keys: map[string]edge{"schema": one(kSchema), "content": named(kMediaType), "examples": named(kExample)}},
	kRequestBody: {keys: map[string]edge{"content": named(kMediaType)}},
	kResponse:    {keys: map[string]edge{"headers": named(kHeader), "content": named(kMediaType), "links": named(kLink)}},
	kMediaType:   {keys: map[string]edge{"schema": one(kSchema), "examples": named(kExample), "encoding": named(kEncoding)}},
	kEncoding:    {keys: map[string]edge{"headers": named(kHeader)}},
	kHeader:      {keys: map[string]edge{"schema": one(kSchema), "content": named(kMediaType), "examples": named(kExample)}},
	kSchema:      {keys: schemaEdges()},
	kComponents: {keys: map[string]edge{"schemas": named(kSchema), "responses": named(kResponse), "parameters": named(kParameter),
		"examples": named(kExample), "requestBodies": named(kRequestBody), "headers": named(kHeader), "links": named(kLink),
		"callbacks": named(kCallback), "pathItems": named(kPathItem)}},
}

func operationEdges() map[string]edge {
	m := map[string]edge{"parameters": one(kParameter)}
	for _, k := range methodOrder {
		m[k] = one(kOperation)
	}
	return m
}

func schemaEdges() map[string]edge {
	m := map[string]edge{"discriminator": one(kDiscriminator), "externalDocs": one(kExternalDocs)}
	for _, k := range []string{"allOf", "anyOf", "oneOf", "prefixItems", "not", "if", "then", "else", "items", "contains", "propertyNames",
		"additionalProperties", "unevaluatedItems", "unevaluatedProperties", "contentSchema"} {
		m[k] = one(kSchema)
	}
	for _, k := range []string{"properties", "patternProperties", "dependentSchemas", "$defs"} {
		m[k] = named(kSchema)
	}
	return m
}

// componentKind is the pos of the entries of components.<section>.
func componentKind(section string) pos { return specs[kComponents].keys[section].k }

// walk visits v as a node of pos k, then its children in key order. visit gets the pos, the node and its location and returns
// whether to look at the children. A list is visited element by element.
func walk(v any, k pos, loc string, visit func(k pos, m map[string]any, loc string) bool) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			walk(x, k, loc, visit)
		}
	case map[string]any:
		if !visit(k, t, loc) {
			return
		}
		sp := specs[k]
		for _, key := range sortedKeys(t) {
			e, listed := sp.keys[key]
			switch {
			case listed && e.named:
				children, _ := t[key].(map[string]any)
				for _, name := range sortedKeys(children) {
					walk(children[name], e.k, loc+"/"+key+"/"+name, visit)
				}
			case listed:
				walk(t[key], e.k, loc+"/"+key, visit)
			case sp.rest != kNone && key != "$ref" && (!sp.ext || !strings.HasPrefix(key, "x-")):
				walk(t[key], sp.rest, loc+"/"+key, visit)
			}
		}
	}
}

// walkRefs calls f for every reference at a real position below v, with its location; each discriminator.mapping value is one too.
func walkRefs(v any, k pos, loc string, f func(ref, loc string)) {
	walk(v, k, loc, func(k pos, m map[string]any, loc string) bool {
		if s, ok := m["$ref"].(string); ok {
			f(s, loc)
		}
		if k == kDiscriminator {
			mappingRefs(m, func(r string) { f(r, loc) })
		}
		return true
	})
}

// callbackItems are the names in a Callback object that hold path items (not $ref, not extensions), in order.
func callbackItems(cb map[string]any) []string {
	var out []string
	for _, k := range sortedKeys(cb) {
		if k != "$ref" && !strings.HasPrefix(k, "x-") {
			out = append(out, k)
		}
	}
	return out
}
