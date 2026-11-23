// Package migrate is the migration runner behind `dq migrate` (F00 8.6, unit U06).
//
// Owner feature: F00 (docs/features/F00-platform-kit.md section 2.2, 3 and 8.6). Files <= 150 lines.
//
// Layout: db/migrations/<module>/<yyyymmddHHMMSS>_<name>[.contract].sql with the headers `-- +module:`, `-- +phase:`,
// `-- +depends: module@version`, `-- +notx`, `-- +release:`, `-- +backfilled:` and the goose markers `-- +goose Up|Down`. Modules run
// in the topological order of db/migrations/modules.yaml (platform first); within a run all pending expand files, then
// (only with Options.Contract) contract files, each behind its gate (CheckGate: min_compatible_release of the target
// release must be newer than the release that introduced every expand file it depends on).
//
// Mechanics: one session advisory lock with its own deadline, one transaction per file, the schema_migrations row in the
// same transaction, `-- +notx` files insert the row dirty first and clear it last (a dirty row blocks every run until
// `repair`), checksums of applied files are verified before anything runs, and the migrate DSN must be a direct
// connection that does not run as a request role (Dial). Errors carry the SQLSTATE only, never SQL text or DSNs.
//
// Exported identifiers beyond the F00 text (no spec, marked unapproved, owner question): Options, Runner and its
// error values, Record, File, Dep, Phase, Module, Closure, Load, LoadModules, ParseFile, BuildPlan, CheckGate, ParseSemver,
// Checksum, PgStore, Dial, CheckDSN, CheckRole, ErrRole, CLI, BootstrapSQL, StepError, ChecksumError, StatusRow.
package migrate
