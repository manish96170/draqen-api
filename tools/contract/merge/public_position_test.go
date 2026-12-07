package merge

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// verdicts reports whether checkOverrides (the merge) and Public each reject src with E_INTERNAL_OVERRIDE.
func verdicts(t *testing.T, src string) (merge, public bool) {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return docVerdicts(doc)
}

func docVerdicts(doc map[string]any) (merge, public bool) {
	var c collector
	checkOverrides(doc, &c)
	for _, p := range c.list() {
		merge = merge || p.Code == CodeInternalOverride
	}
	_, err := Public(doc)
	ps, _ := err.(Problems)
	for _, p := range ps {
		public = public || p.Code == CodeInternalOverride
	}
	return merge, public
}

const lookalike = "{$ref: '#/components/pathItems/T', x-internal: false}"

func payloadDoc(where string) string {
	return "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    get:\n      operationId: g\n" + where +
		"      responses:\n        \"200\": {description: ok}\ncomponents:\n  pathItems:\n    T:\n" + internalOp
}

func TestPayloadThatLooksLikeAPathItemIsNotRejected(t *testing.T) {
	for _, where := range []string{
		"      x-example: " + lookalike + "\n",
		"      requestBody: {content: {application/json: {schema: {type: object, default: " + lookalike + ", enum: [" + lookalike + "], const: " + lookalike + "}, example: " + lookalike + ", examples: {a: {value: " + lookalike + "}}}}}\n",
		"      parameters: [{name: q, in: query, example: " + lookalike + ", schema: {type: object, default: " + lookalike + "}}]\n",
	} {
		src := payloadDoc(where)
		if m, p := verdicts(t, src); m || p {
			t.Fatalf("payload rejected (merge %v, public %v):\n%s", m, p, where)
		}
		out := publicText(t, src)
		if !strings.Contains(out, "pathItems/T") || !strings.Contains(out, "x-internal: false") {
			t.Fatalf("payload was changed:\n%s", out)
		}
	}
	frag := strings.ReplaceAll(payloadDoc("      tags: [t]\n      x-example: "+lookalike+"\n"), "get:\n      operationId: g", "get:\n      operationId: g")
	frag = strings.Replace(frag, internalOp, strings.Replace(internalOp, "operationId: g,", "operationId: h, tags: [t],", 1), 1)
	if _, err := render(t, map[string]string{"a.yaml": frag}); err != nil {
		t.Fatalf("the fragment must merge: %v", err)
	}
}

func TestRealPathItemPositionsAreStillChecked(t *testing.T) {
	cb := func(where string) string {
		return "      callbacks:\n        ev:\n          x:\n            $ref: '#/components/pathItems/T'\n            x-internal: false\n" + where
	}
	for name, src := range map[string]string{
		"paths":         strings.Replace(payloadDoc(""), "  /p:\n", "  /q:\n    $ref: '#/components/pathItems/T'\n    x-internal: false\n  /p:\n", 1),
		"webhooks":      strings.Replace(payloadDoc(""), "components:", "webhooks:\n  w:\n    $ref: '#/components/pathItems/T'\n    x-internal: false\ncomponents:", 1),
		"callback":      payloadDoc(cb("")),
		"componentcb":   strings.Replace(payloadDoc(""), "  pathItems:", "  callbacks:\n    C:\n      x:\n        $ref: '#/components/pathItems/T'\n        x-internal: false\n  pathItems:", 1),
		"componentitem": strings.Replace(payloadDoc(""), "    T:\n", "    U:\n      $ref: '#/components/pathItems/T'\n      x-internal: false\n    T:\n", 1),
	} {
		if m, p := verdicts(t, src); !m || !p {
			t.Fatalf("%s: both must reject (merge %v, public %v)", name, m, p)
		}
	}
}

func TestMergeAndPublicAgreeInsideInternalParents(t *testing.T) {
	override := "          x:\n            $ref: '#/components/pathItems/T'\n            x-internal: false\n"
	internalOpCb := strings.Replace(payloadDoc("      x-internal: true\n      callbacks:\n        ev:\n"+override), "responses:", "responses:", 1)
	internalItemCb := strings.Replace(payloadDoc("      callbacks:\n        ev:\n"+override), "paths:\n  /p:\n", "paths:\n  /p:\n    x-internal: true\n", 1)
	publicCb := payloadDoc("      callbacks:\n        ev:\n" + override)
	for name, want := range map[string]bool{"internal operation": false, "internal path item": false, "public operation": true} {
		src := map[string]string{"internal operation": internalOpCb, "internal path item": internalItemCb, "public operation": publicCb}[name]
		m, p := verdicts(t, src)
		if m != want || p != want {
			t.Fatalf("%s: want both %v, got merge %v public %v", name, want, m, p)
		}
	}
}
