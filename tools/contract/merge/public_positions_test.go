package merge

import (
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// posCase is one position at which a reference to components.<sec>.T can be written. op is placed in the operation, item in the path
// item. paths, when set, replaces the whole paths section (with %s for an extra line that makes the referrer internal).
type posCase struct {
	name, sec, op, item, paths, hooks string
	inlined                           bool // a path item reference is replaced by a pruned copy, so the component goes and its content stays
}

const okResp = "responses: {\"200\": {description: ok}}"

func ref(sec string) string { return "{$ref: '#/components/" + sec + "/T'}" }

var targets = map[string]string{
	"schemas": "{type: object}", "responses": "{description: r}", "parameters": "{name: q, in: query, schema: {type: string}}",
	"requestBodies": "{content: {application/json: {schema: {type: object}}}}", "headers": "{schema: {type: string}}",
	"examples": "{value: 1}", "links": "{description: l}",
	"callbacks": "{'{$u}': {post: {operationId: cbOp, " + okResp + "}}}",
	"pathItems": "{get: {operationId: piOp, " + okResp + "}}",
}

func schemaIn(s string) string {
	return "requestBody: {content: {application/json: {schema: " + s + "}}}"
}

func positionCases() []posCase {
	cs := []posCase{
		{name: "response", sec: "responses", op: "responses: {\"200\": " + ref("responses") + "}"},
		{name: "parameter", sec: "parameters", op: "parameters: [" + ref("parameters") + "]"},
		{name: "item parameter", sec: "parameters", item: "    parameters: [" + ref("parameters") + "]\n"},
		{name: "requestBody", sec: "requestBodies", op: "requestBody: " + ref("requestBodies")},
		{name: "response header", sec: "headers", op: "responses: {\"200\": {description: ok, headers: {h: " + ref("headers") + "}}}"},
		{name: "encoding header", sec: "headers", op: "requestBody: {content: {multipart/form-data: {schema: {type: object}, encoding: {f: {headers: {h: " + ref("headers") + "}}}}}}"},
		{name: "media example", sec: "examples", op: "requestBody: {content: {application/json: {examples: {e: " + ref("examples") + "}}}}"},
		{name: "parameter example", sec: "examples", op: "parameters: [{name: q, in: query, schema: {type: string}, examples: {e: " + ref("examples") + "}}]"},
		{name: "header example", sec: "examples", op: "responses: {\"200\": {description: ok, headers: {h: {schema: {type: string}, examples: {e: " + ref("examples") + "}}}}}"},
		{name: "link", sec: "links", op: "responses: {\"200\": {description: ok, links: {l: " + ref("links") + "}}}"},
		{name: "callback", sec: "callbacks", op: "callbacks: {cb: " + ref("callbacks") + "}"},
		{name: "callback item", inlined: true, sec: "pathItems", op: "callbacks: {cb: {'{$u}': " + ref("pathItems") + "}}"},
		{name: "path", inlined: true, sec: "pathItems", paths: "  /p: {$ref: '#/components/pathItems/T'%s}\n"},
		{name: "webhook", inlined: true, sec: "pathItems", hooks: "  w: {$ref: '#/components/pathItems/T'%s}\n"},
		{name: "link operationId", sec: "pathItems", op: "responses: {\"200\": {description: ok, links: {l: {operationId: piOp}}}}"},
		{name: "link operationRef", sec: "pathItems", op: "responses: {\"200\": {description: ok, links: {l: {operationRef: '#/components/pathItems/T/get'}}}}"},
		{name: "link to callback operation", sec: "callbacks", op: "responses: {\"200\": {description: ok, links: {l: {operationId: cbOp}}}}"},
		{name: "operation in callback", sec: "requestBodies", op: "callbacks: {cb: {'{$u}': {post: {operationId: in, requestBody: " + ref("requestBodies") + ", " + okResp + "}}}}"},
		{name: "discriminator ref", sec: "schemas", op: schemaIn("{discriminator: {propertyName: k, mapping: {a: '#/components/schemas/T'}}}")},
		{name: "discriminator name", sec: "schemas", op: schemaIn("{discriminator: {propertyName: k, mapping: {a: T}}}")},
		{name: "parameter content", sec: "schemas", op: "parameters: [{name: q, in: query, content: {application/json: {schema: " + ref("schemas") + "}}}]"},
		{name: "parameter schema", sec: "schemas", op: "parameters: [{name: q, in: query, schema: " + ref("schemas") + "}]"},
		{name: "header schema", sec: "schemas", op: "responses: {\"200\": {description: ok, headers: {h: {schema: " + ref("schemas") + "}}}}"},
		{name: "header content", sec: "schemas", op: "responses: {\"200\": {description: ok, headers: {h: {content: {application/json: {schema: " + ref("schemas") + "}}}}}}"},
		{name: "response content", sec: "schemas", op: "responses: {\"200\": {description: ok, content: {application/json: {schema: " + ref("schemas") + "}}}}"},
	}
	for _, kw := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		cs = append(cs, posCase{name: "schema " + kw, sec: "schemas", op: schemaIn("{" + kw + ": [" + ref("schemas") + "]}")})
	}
	for _, kw := range []string{"not", "if", "then", "else", "items", "contains", "propertyNames", "additionalProperties", "unevaluatedItems", "unevaluatedProperties", "contentSchema"} {
		cs = append(cs, posCase{name: "schema " + kw, sec: "schemas", op: schemaIn("{" + kw + ": " + ref("schemas") + "}")})
	}
	for _, kw := range []string{"properties", "patternProperties", "dependentSchemas", "$defs"} {
		cs = append(cs, posCase{name: "schema " + kw, sec: "schemas", op: schemaIn("{" + kw + ": {a: " + ref("schemas") + "}}")})
	}
	return cs
}

func (c posCase) doc(internal bool) string {
	extra, flag := "", ""
	if internal {
		extra, flag = ", x-internal: true", "      x-internal: true\n"
	}
	paths := "paths:\n  /p:\n" + c.item + "    get:\n      operationId: g\n" + flag + "      " + c.op + "\n"
	if !strings.Contains(c.op, "responses:") {
		paths += "      " + okResp + "\n"
	}
	doc := "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\n"
	switch {
	case c.paths != "":
		doc += "paths:\n" + fmt.Sprintf(c.paths, extra)
	case c.hooks != "":
		doc += "paths: {}\nwebhooks:\n" + fmt.Sprintf(c.hooks, extra)
	default:
		doc += paths
	}
	return doc + "components:\n  " + c.sec + ":\n    T: " + targets[c.sec] + "\n"
}

func publicDoc(t *testing.T, src string) (map[string]any, error) {
	t.Helper()
	return publicOf(t, src)
}

func hasT(pub map[string]any, sec string) bool {
	comps, _ := pub["components"].(map[string]any)
	items, _ := comps[sec].(map[string]any)
	_, ok := items["T"]
	return ok
}

// shown reports whether the target of the case is in the public view: the component itself, or for an inlined path item its content.
func (c posCase) shown(t *testing.T, internal bool) bool {
	t.Helper()
	pub, err := publicDoc(t, c.doc(internal))
	if err != nil {
		t.Fatalf("%s: %v\n%s", c.name, err, c.doc(internal))
	}
	if !c.inlined {
		return hasT(pub, c.sec)
	}
	out, _ := YAML(pub)
	return strings.Contains(string(out), "piOp") && !hasT(pub, c.sec)
}

func TestEveryReferencePositionKeepsItsTargetWhenPublicAndDropsItWhenInternal(t *testing.T) {
	for _, c := range positionCases() {
		if !c.shown(t, false) {
			t.Fatalf("%s: the target must survive when the referrer is public\n%s", c.name, c.doc(false))
		}
		if c.shown(t, true) {
			t.Fatalf("%s: the target must be dropped when the referrer is internal\n%s", c.name, c.doc(true))
		}
	}
}

func TestSecuritySchemesAlwaysStay(t *testing.T) {
	var doc map[string]any
	src := "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\nsecurity: [{s: []}]\npaths:\n  /p:\n    get: {operationId: g, x-internal: true, security: [{s: []}], " + okResp + "}\ncomponents:\n  securitySchemes:\n    s: {type: http, scheme: bearer}\n"
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	pub, err := Public(doc)
	comps, _ := pub["components"].(map[string]any)
	if schemes, _ := comps["securitySchemes"].(map[string]any); err != nil || schemes["s"] == nil {
		t.Fatalf("security schemes must stay: %v", err)
	}
}
