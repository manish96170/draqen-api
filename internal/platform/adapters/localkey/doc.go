// Package localkey is the keybox.Box adapter that keeps its KEKs on the local disk (the "localfile" provider, F27-I58).
//
// Custody model: a master key (32 bytes) comes from a file or an environment variable named in Config, never inline. Each KEK is 32 random
// bytes stored in the key directory, encrypted with AES-256-GCM under the master key and bound to its id and version. A KEK id is a name
// ("tenant-kek"); every version of it is a separate file, so rotation adds a version and old wrapped keys keep working until they are
// rewrapped. A wrapped DEK is 0x01 | KEK version | 12-byte random nonce | AES-256-GCM(KEK, DEK, aad), the aad being the KEK id, the version and
// the caller's context, so another tenant's context or another KEK fails with KindIntegrity.
//
// Nonce budget: nonces are random 96-bit values, so keep each KEK version under 2^32 (about four billion) wraps; GCM's collision risk
// grows with the count. Rotate (and rewrap) well before that; at tenant-key volumes this is years, but there is no counter that warns you.
// MasterKeyEnv must be named DRAQEN_* (not a database or AWS credential name) and is unset from the process environment once read, so a
// second New with the same variable needs it set again; a master key whose bytes are all equal is refused.
//
// This is software custody on one machine: anyone who can read the master key and the key directory can read every DEK. The key directory
// and the master key must be backed up separately from the database backup, and a production stage should warn when this provider is used
// (runtimecfg). Zeroisation is best effort: Go may keep copies the runtime does not let us wipe. No error or log line holds key bytes.
package localkey
