// Command registries merges internal/<module>/registry/{permissions,settings,events}.yaml
// into internal/gen/registries_gen.go.
//
//	go run ./tools/gen/registries -catalog <docs>/catalogs [-root .] [-out PATH] [-check] [-no-verify]
//
// Owner feature: F00 (U41). The generated file is not committed (as for eventcat
// and permcat); CI regenerates it and runs the same command with -check.
// Permission atoms, entitlement keys and event types are validated against the
// merged catalogues that eventcat and permcat read (re-verified with catverify).
//
// Decoding: since U76 the three generators share tools/gen/internal/vocab, so they decode the merged catalogues identically
// (structure, sections, columns, duplicates). Decoding is not validation: permcat additionally enforces the U82 rules (member
// types, scopes, instance, gates, protected ids) and registries does not. CI must therefore run eventcat and permcat on the same
// -catalog before registries; u03gate_test.go holds the divergence tests and runs them when DRAQEN_CATALOGS is set.
//
// i18n (proposal awaiting owner confirmation): F00 lists emit_i18n.go but defines no output or key pattern, so U41 has no i18n emitter.
// The key-parity check belongs to the apperr/i18n-keys test (F00 accessibility section) and to F26-U09 aggregation.
package main
