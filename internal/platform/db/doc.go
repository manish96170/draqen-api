// Package db provides pools, modes (neon default, rds, rds-proxy, pg) and transactions (F00 2.2 platform/db, ADR-011 section 5).
//
// Owner feature: F00. Implemented by U05, U55, U60. Rules that bind every implementation:
// no session state in any mode (context travels only via set_config(..., true) inside the tx), Open never dials,
// WithTx runs app.set_context first, fn may be re-run on 40001/40P01 so it must be free of external side effects,
// the api profile has no system pool. Frozen by U00: signatures only.
package db
