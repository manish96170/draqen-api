package merge

import (
	"strings"
	"testing"
)

// uriDoc has one URI-valued field at the place named by where, set to uri.
func uriDoc(where, uri string) string {
	head := "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0%s}\n%s"
	info, root := "", ""
	op, schema, comps := "", "{type: object}", ""
	switch where {
	case "termsOfService":
		info = ", termsOfService: '" + uri + "'"
	case "contact url":
		info = ", contact: {url: '" + uri + "'}"
	case "license url":
		info = ", license: {name: l, url: '" + uri + "'}"
	case "root externalDocs":
		root = "externalDocs: {url: '" + uri + "'}\n"
	case "tag externalDocs":
		root = "tags: [{name: t, externalDocs: {url: '" + uri + "'}}]\n"
	case "operation externalDocs":
		op = "externalDocs: {url: '" + uri + "'}, "
	case "schema externalDocs":
		schema = "{type: object, externalDocs: {url: '" + uri + "'}}"
	case "component example":
		comps = "  examples:\n    E: {externalValue: '" + uri + "'}\n"
	case "media example":
		op = "requestBody: {content: {application/json: {examples: {e: {externalValue: '" + uri + "'}}}}}, "
	}
	return strings.Replace(head, "%s", info, 1)[:len(head)-4+len(info)] + root +
		"paths:\n  /p:\n    get: {operationId: g, " + op + okResp + ", x-note: {externalValue: '#/lookalike'}}\n" +
		"components:\n  schemas:\n    T: " + schema + "\n" + comps
}

var uriPlaces = []string{"termsOfService", "contact url", "license url", "root externalDocs", "tag externalDocs", "operation externalDocs",
	"schema externalDocs", "component example", "media example"}

func TestLocalURIsAreRejectedEverywhereTheyCouldPointIntoTheDocument(t *testing.T) {
	for _, where := range uriPlaces {
		src := uriDoc(where, "#/components/examples/Target/value")
		_, err := publicOf(t, src)
		if ps, _ := err.(Problems); len(ps) == 0 || ps[0].Code != CodeRefUnsupported || !strings.Contains(ps[0].Detail, "local reference") {
			t.Fatalf("%s: want %s from Public, got %v\n%s", where, CodeRefUnsupported, err, src)
		}
		frag := strings.Replace(src, "get: {operationId: g,", "get: {operationId: g, tags: [t],", 1)
		files := map[string]string{"a.yaml": frag}
		switch where {
		case "root externalDocs":
			continue // the merge does not carry a fragment's root externalDocs into the document
		case "termsOfService", "contact url", "license url":
			i := strings.Index(frag, "info: {")
			files["_base.yaml"] = strings.Replace(baseYAML, "info: {title: T, version: 1.0.0}", frag[i:i+strings.Index(frag[i:], "\n")], 1)
		}
		frags, err := Load(write(t, files))
		if err != nil {
			t.Fatalf("%s: %v", where, err)
		}
		if _, err := Merge(frags); err == nil || !strings.Contains(err.Error(), CodeRefUnsupported) {
			t.Fatalf("%s: the merge must reject it, got %v", where, err)
		}
	}
}

func TestNonLocalURIsAndPayloadAreLeftAlone(t *testing.T) {
	for _, where := range uriPlaces {
		for _, uri := range []string{"https://example.com/x", "docs/example.json", "./example.json"} {
			pub, err := publicOf(t, uriDoc(where, uri))
			if err != nil {
				t.Fatalf("%s %s: %v", where, uri, err)
			}
			if out, _ := YAML(pub); !strings.Contains(string(out), uri) && where != "component example" && where != "schema externalDocs" {
				t.Fatalf("%s: %s was changed:\n%s", where, uri, out)
			}
		}
	}
}
