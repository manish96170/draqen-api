// Package conformance is the contract and conformance harness of F00-U27 (testing-strategy section 3). It runs the example request of every
// operation of a contract document against a handler and validates the response with kin-openapi: status and body against the declared
// response, error bodies against `Problem`, and the header rules of 12-api-conventions section 8 (X-Request-Id, X-RateLimit-*).
//
// The document is a merged contract file or one fragment under contract/ (each fragment resolves its own `$ref`s to common.yaml). Nothing here
// uses the network: a handler runs in process (HandlerDoer) or a test supplies its own Doer. Schemathesis is an external tool and stays a
// documented hook (schemathesis.go), not a CI job.
package conformance
