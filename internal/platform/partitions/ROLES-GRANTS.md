# Roles and grants of the partition job (F00-U67)

- **Creating a partition** is DDL on a table owned by the schema owner (`draqen_migrate` or `draqen_owner`). Postgres demands ownership of the parent, so no definer
  function can do it and no runtime role can (`TestU67RuntimeRolesCannotCreatePartitions`). `Creator` runs on the owner connection of `migrate.Up` (see "Who runs the creator" in `docs/runbooks/partitions.md`); it never runs on the worker's system pool,
  and `tick-partitions` only reads (`partition_gate`, `partition_registry`).
- Every created partition gets `ENABLE` and `FORCE ROW LEVEL SECURITY`, no policy of its own, and exactly the table and column grants of its parent (the parent's
  ACL is read and copied; a PUBLIC entry, a grant option or a privilege other than SELECT, INSERT, UPDATE, DELETE is refused, not copied).
- **`partition_gate`**: `draqen_app`, `draqen_worker` and `draqen_system` have SELECT; nobody writes it except the trigger function `ops.partition_default_guard()`
  (owner `draqen_definer`, UPDATE on `default_rows` and `flipped_at`; EXECUTE for the owner only; a later migration lends itself EXECUTE to attach the trigger to a new DEFAULT partition).
- A new PART table must, in its own migration: create its DEFAULT partition with the same RLS and grants, add its `partition_gate` row and the two triggers
  (`partition_default_count`, `partition_default_truncate`), and register its partitions in `partition_registry`. `Report` fails for a registered
  table without a gate row, and `Check` fails for an unknown table name.
- No DEFAULT partition can be read across tenants (FORCE RLS, no policy). **Re-homing** (`Creator.Rehome`, `dq migrate rehome`) runs as the table owner: inside one transaction it lifts FORCE on the DEFAULT partition and on each target partition and restores it before the commit, so no other session sees the open state. It needs ownership, TRUNCATE and INSERT on the partitions, which the owner has; no runtime role can run it.
- **The alert.** `tick-partitions` (system role) calls `ops.raise_partition_default_used(text)`, a definer function (`draqen_definer`, EXECUTE for `draqen_system` only). The system role may insert only the lag alert into the outbox and cannot read it back; the function holds the one extra INSERT (policy `definer_partition_alert_insert`: no workspace, this event type), takes only a table name, and reads the count and time from `partition_gate`.
- **Locks.** The DDL transaction runs under its own `lock_timeout` (default 2 s) and retries a lock timeout up to 3 times with a jittered back-off, then returns `ErrLockTimeout` (writers wait at most the timeout behind it).
  An existing partition with other bounds is `ErrBoundsMismatch`.
- **Counter start.** The migration cannot count a DEFAULT partition (FORCE RLS applies to the owner; expand files may not drop a counting policy). A DEFAULT partition with an empty heap starts open, any other starts
  blocked with at least one row; the owner clears a really empty one with `TRUNCATE` (not subject to RLS; the trigger resets the count).
- **Who runs the creator.** `migrate.Up` runs it after the files, on the `draqen_migrate` connection, so `dq migrate up`, the Lambda custom-resource profile and `MIGRATE_ON_BOOT` all get it;
  `dq migrate partitions` runs only that step. The system role reads `partition_registry` for the coverage check and gains no other privilege.
