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
// Decoding: since U76 the three generators share tools/gen/internal/vocab, so the merged catalogues are decoded and validated
// identically; u03gate_test.go holds the divergence test and, when DRAQEN_CATALOGS is set, runs eventcat and permcat on the same -catalog.
//
// i18n (proposal awaiting owner confirmation): F00 lists emit_i18n.go but defines no output or key pattern, so U41 has no i18n emitter.
// The key-parity check belongs to the apperr/i18n-keys test (F00 accessibility section) and to F26-U09 aggregation.
package main
