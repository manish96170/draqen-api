// Package partitions is the partition job v2 of F00-U67 (data-model/06 DEC-3 and 14.3): the retention classes S, M and L read from partition_registry,
// the creation of partitions up to the pre-creation horizon, and the coverage check. The write gate of the DEFAULT partitions and the tick that reports it
// are in package gate, which links the request-side packages: this package stays light because migrate.Up runs the creator.
//
// Creating a partition is DDL on a table owned by the schema owner, so Creator needs an owner connection (draqen_migrate or draqen_owner, the identities
// internal/platform/migrate accepts); no runtime role can create a partition and no definer function can, because Postgres demands ownership of the parent.
// The job drops nothing: dropping is the purge job and U68. Files <= 150 lines.
package partitions
