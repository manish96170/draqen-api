// Package keybox is the envelope-key port: a KEK held by the provider wraps data keys (DEKs) (portability.md section 3.7).
//
// Owner feature: F27 (unit I47). Interface and in-memory Fake only; aws-kms, gcp-kms, oci-vault, vault-transit and localfile are
// adapters (I03, I54, I56, I58). secrets.Seal and secrets.Open of F00 call this port; they stay the public API.
// Secrets rule: a plain DEK exists only in memory, in the slice returned to the caller, who zeroes it after use. No error, String or log line
// of this package ever contains a DEK or wrapped bytes.
package keybox
