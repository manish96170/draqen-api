package merge

import (
	"strings"
	"testing"
)

func linkDoc(link, itemOp string) string {
	return "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    get:\n      operationId: g\n      responses: {\"200\": {description: ok, links: {l: " + link + "}}}\n" +
		"components:\n  pathItems:\n    T:\n      get: {operationId: piOp" + itemOp + ", " + okResp + "}\n"
}

func TestLinkToAnInternalOperationFailsClosed(t *testing.T) {
	for _, link := range []string{"{operationId: piOp}", "{operationRef: '#/components/pathItems/T/get'}"} {
		tagged := func(itemOp string) map[string]string {
			src := strings.ReplaceAll(linkDoc(link, itemOp), "{operationId:", "{tags: [t], operationId:")
			return map[string]string{"a.yaml": strings.Replace(src, "      operationId: g\n", "      operationId: g\n      tags: [t]\n", 1)}
		}
		wantCode(t, tagged(", x-internal: true"), CodeRefDangling, "link")
		if _, err := render(t, tagged("")); err != nil {
			t.Fatalf("%s: a link to a public operation must render: %v", link, err)
		}
	}
}

func TestAnchorAndDynamicKeywordsAreRejected(t *testing.T) {
	for _, kw := range []string{"$dynamicRef", "$recursiveRef", "$dynamicAnchor", "$recursiveAnchor", "$anchor"} {
		schema := "{" + kw + ": '#/components/schemas/T'}"
		src := "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    get: {operationId: g, requestBody: {content: {application/json: {schema: " + schema + "}}}, " + okResp + "}\ncomponents:\n  schemas:\n    T: {type: object}\n"
		_, err := publicOf(t, src)
		if ps, _ := err.(Problems); len(ps) == 0 || ps[0].Code != CodeRefUnsupported || !strings.Contains(ps[0].Detail, kw) {
			t.Fatalf("%s: want %s from Public, got %v", kw, CodeRefUnsupported, err)
		}
		frag := strings.ReplaceAll(src, "operationId: g,", "operationId: g, tags: [t],")
		wantCode(t, map[string]string{"a.yaml": frag}, CodeRefUnsupported, kw)
		frags, err := Load(write(t, map[string]string{"a.yaml": frag}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Merge(frags); err == nil || !strings.Contains(err.Error(), CodeRefUnsupported) {
			t.Fatalf("%s: the merge itself must reject it, got %v", kw, err)
		}
	}
	if _, err := publicOf(t, "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    get: {operationId: g, x-note: {$anchor: x}, "+okResp+", requestBody: {content: {application/json: {schema: {properties: {$anchor: {type: string}}}}}}}\n"); err != nil {
		t.Fatalf("payload and property names must not be rejected: %v", err)
	}
}
