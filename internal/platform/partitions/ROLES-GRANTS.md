# Roles and grants of the partition job (F00-U67)

- **Creating a partition** is DDL on a table owned by the schema owner (`draqen_migrate` or `draqen_owner`). Postgres demands ownership of the parent, so no definer
  function can do it and no runtime role can (`TestU67RuntimeRolesCannotCreatePartitions`). `Creator` runs on an owner connection that the deploy wires in; the job
  never runs on the worker's system pool.
- Every created partition gets `ENABLE` and `FORCE ROW LEVEL SECURITY`, no policy of its own, and exactly the table and column grants of its parent (the parent's
  ACL is read and copied; a PUBLIC entry, a grant option or a privilege other than SELECT, INSERT, UPDATE, DELETE is refused, not copied).
- **`partition_gate`**: `draqen_app`, `draqen_worker` and `draqen_system` have SELECT; nobody writes it except the trigger function `ops.partition_default_guard()`
  (owner `draqen_definer`, UPDATE on `default_rows` and `flipped_at`; EXECUTE for the owner only; a later migration lends itself EXECUTE to attach the trigger to a new DEFAULT partition).
- A new PART table must, in its own migration: create its DEFAULT partition with the same RLS and grants, add its `partition_gate` row and the two triggers
  (`partition_default_count`, `partition_default_truncate`), and register its partitions in `partition_registry`. `Report` fails for a registered
  table without a gate row, and `Check` fails for an unknown table name.
- No DEFAULT partition can be read across tenants (FORCE RLS, no policy), so moving rows out of one needs a path that is not part of this unit (OPEN).
