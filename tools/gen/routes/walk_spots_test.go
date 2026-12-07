package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// spotsDoc has one EXTn marker in every extension-capable object type of OpenAPI 3.1.
const spotsDoc = `openapi: 3.1.0
servers:
  - url: /v1
    EXT0
    variables:
      v: {default: a, EXT1}
info: {title: t, version: "1", EXT2, contact: {EXT3}, license: {name: l, EXT4}}
tags:
  - {name: t, EXT5, externalDocs: {url: 'http://x', EXT46}}
externalDocs: {url: 'http://x', EXT6}
paths:
  /a:
    EXT7
    parameters:
      - {name: q, in: query, EXT8, schema: {type: string, EXT9}}
    get:
      operationId: a
      externalDocs: {url: 'http://x', EXT45}
      x-permissions: [a.read]
      x-entitlement: null
      EXT10
      requestBody:
        EXT11
        content:
          application/json:
            EXT12
            schema: {type: object, EXT13}
            encoding:
              f: {EXT14, headers: {h: {schema: {type: string}, EXT15}}}
      responses:
        EXT16
        "200":
          description: ok
          EXT17
          headers:
            x-request-id: {schema: {type: string}, EXT18}
          content:
            application/json:
              schema: {EXT19}
              examples: {e: {EXT20, value: {}}}
          links:
            l: {operationRef: x, EXT21, server: {url: /x, EXT22}}
      callbacks:
        cb:
          EXT23
          '{$request.body#/u}':
            post: {operationId: cbop, responses: {"200": {description: ok}}, EXT24}
webhooks:
  hook:
    post: {operationId: hk, responses: {"200": {description: ok}}, EXT25}
components:
  EXT26
  schemas:
    S:
      type: object
      EXT27
      properties: {p: {type: string, EXT28}}
      allOf: [{EXT29}]
      items: {EXT30}
      $defs: {d: {EXT31}}
      discriminator: {propertyName: p, mapping: {x-a: b}, EXT32}
      xml: {name: n, EXT33}
      externalDocs: {url: 'http://x', EXT47}
  securitySchemes:
    O:
      type: oauth2
      EXT34
      flows:
        EXT35
        implicit: {authorizationUrl: x, scopes: {x-scope: d}, EXT36}
  parameters: {P: {name: p, in: query, EXT37}}
  examples: {E: {EXT38, value: 1}}
  requestBodies: {R: {EXT39, content: {}}}
  headers: {H: {EXT40}}
  responses: {Rs: {description: r, EXT41}}
  callbacks: {C: {EXT42}}
  pathItems: {PI: {EXT43}}
  links: {L: {EXT44}}
`

const spotCount = 48

var markerRe = regexp.MustCompile(`EXT\d+`)

func spotDoc(bad string, at int) string {
	return markerRe.ReplaceAllStringFunc(spotsDoc, func(m string) string {
		if m == fmt.Sprintf("EXT%d", at) {
			return bad
		}
		return "x-module: m"
	})
}

func TestSpotsDocIsCleanWithValidExtensions(t *testing.T) {
	if errs := docErrors(spotDoc("x-module: m", -1)); len(errs) > 0 {
		t.Fatalf("%v", errs)
	}
}

func TestBadExtensionIsCaughtAtEveryObjectType(t *testing.T) {
	for bad, want := range map[string]string{
		"x-internal: nope":  "must be a boolean",
		"x-permission: old": "renamed",
		"x-Internal: true":  "lower case",
		"x-foo: 1":          "unknown extension",
	} {
		for i := 0; i < spotCount; i++ {
			if errs := docErrors(spotDoc(bad, i)); !hasMsg(errs, want) {
				t.Errorf("EXT%d %q not caught: %v", i, bad, errs)
			}
		}
	}
}

func TestNameOnlyMapsKeepLegitimateXNames(t *testing.T) {
	doc := strings.Replace(spotDoc("x-module: m", -1), "  parameters: {P:", "  parameters: {x-request-id: {name: x-request-id, in: header}, P:", 1)
	doc = strings.Replace(doc, "  schemas:\n", "  schemas:\n    x-thing: {type: object, properties: {x-request-id: {type: string}}}\n", 1)
	doc = strings.Replace(doc, "          content:\n            application/json:\n              schema: {x-module: m}", "          content:\n            x-weird/type:\n              schema: {x-module: m}", 1)
	for _, want := range []string{"x-weird/type", "x-thing:", "name: x-request-id"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("fixture lacks %s", want)
		}
	}
	if errs := docErrors(doc); len(errs) > 0 {
		t.Errorf("legitimate names rejected: %v", errs)
	}
}
