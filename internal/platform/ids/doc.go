// Package ids generates identifiers: UUIDv7, monotonic within a process (F00 2.2).
//
// Owner feature: F00. Implemented by U01. IDs are uuid.UUID (github.com/google/uuid); never call uuid.New elsewhere.
// Seeded gives deterministic ids for testkit. Frozen by U00: signatures only.
package ids
