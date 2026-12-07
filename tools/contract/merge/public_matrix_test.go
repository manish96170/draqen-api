package merge

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPayloadRefsDoNotKeepComponentsInThePublicFile(t *testing.T) {
	frag := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  /p:\n    get:\n      operationId: pub\n      tags: [t]\n" +
		"      x-example: {a: {$ref: '#/components/pathItems/T', x-internal: false}, b: {$ref: '#/components/schemas/Hid'}}\n" +
		"      x-direct: {$ref: '#/components/schemas/Hid'}\n" +
		"      responses: {\"200\": {description: ok, content: {application/json: {example: {$ref: '#/components/schemas/Hid'}, examples: {e: {value: {$ref: '#/components/schemas/Hid'}}}, schema: {type: object, default: {$ref: '#/components/schemas/Hid'}}}}}}\n" +
		"  /i:\n    get:\n      operationId: hidden\n      x-internal: true\n      tags: [t]\n      responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Hid'}}}}}\n" +
		"components:\n  schemas:\n    Hid: {type: object}\n  pathItems:\n    T:\n      get: {operationId: other, x-internal: true, tags: [t], responses: {\"200\": {description: ok}}}\n"
	out, err := render(t, map[string]string{"a.yaml": frag})
	if err != nil {
		t.Fatal(err)
	}
	pub := string(out[FilePublicYAML])
	if strings.Contains(pub, "Hid:") || strings.Contains(pub, "pathItems:") || strings.Contains(pub, "hidden") || !strings.Contains(pub, "operationId: pub") {
		t.Fatalf("payload $ref kept or exposed internal content:\n%s", pub)
	}
	if !strings.Contains(pub, "'#/components/schemas/Hid'") {
		t.Fatalf("the payload itself must stay as written:\n%s", pub)
	}
}

func TestCallbackExtensionsArePayload(t *testing.T) {
	cbDoc := func(cb string) string {
		return "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    get:\n      operationId: g\n      responses: {\"200\": {description: ok}}\n      callbacks:\n        ev:\n" + cb +
			"components:\n  callbacks:\n    C:\n      '{$url}': {post: {operationId: c, responses: {\"200\": {description: ok}}}}\n  pathItems:\n    T:\n" + internalOp
	}
	look := "          x-example: " + lookalike + "\n"
	for name, cb := range map[string]string{
		"extension":          look,
		"extension and item": look + "          '{$url}': {post: {operationId: p, responses: {\"200\": {description: ok}}}}\n",
		"callback ref":       "          $ref: '#/components/callbacks/C'\n" + look,
	} {
		src := cbDoc(cb)
		if m, p := verdicts(t, src); m || p {
			t.Fatalf("%s: rejected (merge %v, public %v)", name, m, p)
		}
		if out := publicText(t, src); !strings.Contains(out, "x-example") || !strings.Contains(out, "pathItems/T") {
			t.Fatalf("%s: the extension was changed:\n%s", name, out)
		}
	}
	leak := cbDoc("          $ref: '#/components/callbacks/C'\n          '{$other}': {post: {operationId: secret, x-internal: true, responses: {\"200\": {description: ok}}}}\n")
	if out := publicText(t, leak); strings.Contains(out, "secret") {
		t.Fatalf("a path item next to a callback $ref leaked:\n%s", out)
	}
}

func TestMergeAndPublicGiveTheSameVerdictOnTheMatrix(t *testing.T) {
	override := "$ref: '#/components/pathItems/T', x-internal: false"
	docs := map[string]struct {
		src    string
		reject bool
	}{
		"path":              {"paths:\n  /p: {" + override + "}\n", true},
		"path extension":    {"paths:\n  x-ext: {" + override + "}\n", false},
		"webhook":           {"webhooks:\n  w: {" + override + "}\n", true},
		"component item":    {"components:\n  pathItems:\n    U: {" + override + "}\n", true},
		"component cb item": {"components:\n  callbacks:\n    C:\n      '{$u}': {" + override + "}\n", true},
		"component cb ext":  {"components:\n  callbacks:\n    C:\n      x-e: {" + override + "}\n", false},
		"op callback item":  {"paths:\n  /p:\n    get:\n      callbacks:\n        ev:\n          '{$u}': {" + override + "}\n", true},
		"op callback ext":   {"paths:\n  /p:\n    get:\n      callbacks:\n        ev:\n          x-e: {" + override + "}\n", false},
		"internal op cb":    {"paths:\n  /p:\n    get:\n      x-internal: true\n      callbacks:\n        ev:\n          '{$u}': {" + override + "}\n", false},
		"x-example":         {"paths:\n  /p:\n    get:\n      x-example: {" + override + "}\n", false},
		"responses ext":     {"paths:\n  /p:\n    get:\n      responses:\n        x-e: {" + override + "}\n", false},
		"example value":     {"paths:\n  /p:\n    get:\n      responses:\n        \"200\":\n          content:\n            application/json:\n              examples:\n                e:\n                  value: {" + override + "}\n", false},
		"schema default":    {"components:\n  schemas:\n    S:\n      default: {" + override + "}\n", false},
		"schema property":   {"components:\n  schemas:\n    S:\n      properties:\n        default: {" + override + "}\n", false},
	}
	var target map[string]any
	if err := yaml.Unmarshal([]byte(strings.TrimLeft(internalOp, " ")), &target); err != nil {
		t.Fatal(err)
	}
	for name, d := range docs {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\n"+d.src), &doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		comps, _ := doc["components"].(map[string]any)
		if comps == nil {
			comps = map[string]any{}
			doc["components"] = comps
		}
		items, _ := comps["pathItems"].(map[string]any)
		if items == nil {
			items = map[string]any{}
			comps["pathItems"] = items
		}
		items["T"] = target
		m, p := docVerdicts(doc)
		if m != p || m != d.reject {
			t.Fatalf("%s: want both %v, got merge %v public %v", name, d.reject, m, p)
		}
	}
}
