// Command registries merges internal/<module>/registry/{permissions,settings,events}.yaml
// into internal/gen/registries_gen.go.
//
//	go run ./tools/gen/registries -catalog <docs>/catalogs [-root .] [-out PATH] [-check] [-no-verify]
//
// Owner feature: F00 (U41). The generated file is not committed (as for eventcat
// and permcat); CI regenerates it and runs the same command with -check.
// Permission atoms, entitlement keys and event types are validated against the
// merged catalogues that eventcat and permcat read (re-verified with catverify).
package main
