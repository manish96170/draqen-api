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
// U03 validation gate (proposal awaiting owner confirmation): eventcat and permcat are package main, so their decoder cannot be
// imported and vocab.go is a narrower reader. CI must run both commands on the same -catalog before this one; u03gate_test.go does so
// when DRAQEN_CATALOGS is set. Extracting a shared decoder from U03 is a recorded follow-up, not done here (U03 files are read-only).
//
// i18n (proposal awaiting owner confirmation): F00 lists emit_i18n.go but defines no output or key pattern, so U41 has no i18n emitter.
// The key-parity check belongs to the apperr/i18n-keys test (F00 accessibility section) and to F26-U09 aggregation.
package main
