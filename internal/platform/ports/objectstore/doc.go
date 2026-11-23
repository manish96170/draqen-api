// Package objectstore is the port for files, exports, raw mail, audit anchors and the site bucket (portability.md section 3.3).
//
// Owner feature: F27 (unit I47). Interfaces and the in-memory Fake only; the s3compat and localfs adapters are I50 and I51.
// Callers branch on Caps (the Cap* constants), not on Provider(). Degradations when a flag is missing are in portability.md 3.3.
// Strict data rules, enforced by ValidateKey, ValidateBucket and the Fake: bucket is one of the five logical names; keys are UTF-8,
// 1 to 1024 bytes, no control characters, no leading "/", no "." or ".." segment; List limit is 1 to MaxListLimit; presigned TTL is
// greater than zero and at most MaxPresignTTL; PresignUpload needs MaxBytes > 0.
package objectstore
