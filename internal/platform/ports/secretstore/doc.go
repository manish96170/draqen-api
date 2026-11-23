// Package secretstore reads secret values from a reference URI (portability.md section 3.7).
//
// Owner feature: F27 (unit I47). Interface, reference parser and in-memory Fake only; env, file, ssm, gcpsm, ocivault and vault are
// adapters (I06, I54, I56, I58). Config holds references (draqen.yaml *_ref), never values.
// Secrets rule: a returned value is a fresh slice the caller zeroes; no error, String or log line here contains a value, and errors name only
// the scheme of a reference, never its path.
package secretstore
