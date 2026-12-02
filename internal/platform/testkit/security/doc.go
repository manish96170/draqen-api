// Package security is the tenant-isolation and RLS security suite (F00-U29, testing-strategy section 2).
//
// Owner feature: F00. The suite runs only under the dbtest build tag, on a real PostgreSQL clone made by the testkit, connected as the plain
// draqen_app role. It proves what the unit tests of batches 3 and 4 only assumed: every table with a workspace_id column (partitions
// included) is ENABLE+FORCE row level security with a USING and WITH CHECK policy on app.workspace_id, refuses no-context, cross-tenant
// read, update, delete and foreign inserts, does not leak GUCs between transactions or pooled connections, and keeps audit_log append-only.
// A tenant table that is neither covered by a generated fixture nor listed with a reason fails the run. The suite must fail when it is run
// through a privileged role (self-tests). The helper files are _test.go files so no production package can import them.
package security
