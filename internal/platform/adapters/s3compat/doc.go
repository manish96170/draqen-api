// Package s3compat is the objects.provider "s3compat" adapter (F27-I50): the S3 API of AWS, MinIO, Floci, Cloudflare R2, GCS interop and
// OCI compat. The object calls (Put, Get, Head, List, Delete, presigned GET and PUT, Object Lock) are the awssdk adapter; this package adds
// what differs per endpoint: validated endpoint and addressing rules (endpoints.go), per-profile quirks and capabilities (quirks.go), an
// SSRF-safe HTTP client, credentials by reference, the presign mode choice POST, PUT or PUT-PROXY (presign.go) and the SigV4 POST policy
// (post_policy.go).
//
// The capability row of the MinIO profile (Post and Lock on) is UNVERIFIED until the I49 suite has run against a real MinIO; Floci and
// the in-process stand-in are the only runs so far.
//
// Multipart is not a capability: the port has no multipart call, and bodies above Config.Objects.MaxPutBytes go through a presigned upload.
package s3compat
