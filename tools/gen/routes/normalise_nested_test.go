package main

import (
	"strings"
	"testing"
)

const nestedDoc = `openapi: 3.1.0
servers: [{url: /v1}]
paths:
  /a:
    get:
      operationId: a
      x-permissions: [a.read]
      x-entitlement: null
      responses: {"200": {description: ok}}
      callbacks:
        ev:
          'u':
            post:
              operationId: cb
              EXT
              responses: {"200": {description: ok}}
webhooks:
  hook:
    post:
      operationId: hk
      EXT
      responses: {"200": {description: ok}}
components:
  parameters:
    P: {name: p, in: query, EXT, schema: {type: string}}
  schemas:
    S:
      type: object
      EXT
      properties:
        x-looks-like-ext: {type: string}
        inner: {type: string, EXT}
      example: {x-anything: 1}
  responses:
    R: {description: r, EXT}
`

func TestExtensionsValidatedEverywhere(t *testing.T) {
	for ext, want := range map[string]string{
		"x-internal: 'true'":               "must be a boolean",
		"x-Internal: true":                 "lower case",
		"X-internal: true":                 "lower case",
		"x-permission: a.read":             "renamed",
		"x-rate-cost: 5":                   "renamed",
		"x-deprecated: true":               "renamed",
		"x-rate-limit: 5":                  "R2-O5",
		"x-mystery: 1":                     "unknown extension",
		"x-draqen-paginated: yes-please":   "must be a boolean",
		"x-draqen-deprecated: {since: v1}": "needs deprecated: true",
		"x-error-codes: [1]":               "must be a map",
		"x-draqen-stability: ''":           "non-empty string",
	} {
		doc := strings.ReplaceAll(nestedDoc, "EXT", ext)
		p := &Problems{}
		parseDoc("t.yaml", []byte(doc), "/v1", p)
		// webhook, callback, parameter, schema, inner schema and response each report once
		n := 0
		for _, e := range p.Errors {
			if strings.Contains(e, want) {
				n++
			}
		}
		if n < 6 {
			t.Errorf("%s: want 6 reports containing %q, got %d: %v", ext, want, n, p.Errors)
		}
	}
}

func TestCleanNestedDocPasses(t *testing.T) {
	doc := strings.ReplaceAll(nestedDoc, "EXT", "x-internal: true")
	p := &Problems{}
	parseDoc("t.yaml", []byte(doc), "/v1", p)
	if len(p.Errors) > 0 {
		t.Errorf("%v", p.Errors)
	}
}
