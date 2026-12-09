# Partitions: who creates them, how to watch them, what to do when rows reach DEFAULT

Owner: platform (F00-U67). Code: `internal/platform/partitions`, `internal/platform/migrate/partitions.go`. Roles: `internal/platform/partitions/ROLES-GRANTS.md`.

## The dates that matter

- The bootstrap partitions of the daily tables `outbox` and `consumer_inbox` end on **2026-12-23** (the last partition covers that day; the range ends 2026-12-24 00:00 UTC).
  From 2026-12-24 a row lands in the DEFAULT partition unless the creator has run.
- The bootstrap partitions of the monthly tables end in 2027-02.
- Nothing is deployed yet, and the creator now runs in every deploy, so the first deploy extends coverage to the horizon (30 days for daily tables, 3 months for monthly).

## Who runs the creator

Creating a partition needs the table owner (`draqen_migrate` or `draqen_owner`); a definer function cannot do it and no runtime role can. The creator therefore runs where the owner connection is:

- `migrate.Up` runs it after the migration files, on the same owner connection. `dq migrate up`, the Lambda custom-resource profile and `MIGRATE_ON_BOOT` all end in `migrate.Up`, so **every deploy extends coverage before the app starts**.
- It runs even when no file is pending. It is idempotent (one advisory lock per table, existence checked again under it), skips quietly when `partition_registry` does not exist yet, and has a time budget (two minutes).
- A failure **fails the migrate run** (fail closed) with the code `partition_step_failed` and the coded cause: `partition_lock_timeout` (the table lock was not granted; retry), `partition_bounds_mismatch` (a relation of the expected name exists with other bounds; a person must fix it), or the database error.
- `dq migrate partitions` runs only this step (DSN from `DB_MIGRATE_DSN`, the owner role). Run it from a scheduled owner job between deploys if deploys can be more than two weeks apart. It is allowed in every stage, like `up`.

## The coverage alert

`tick-partitions` (every minute, the system role, read only) runs `gate.GateTick` (package `partitions/gate`): the write gate report and `ReportCoverage`. For every daily table with fewer than **14** whole days of partitions ahead of now it calls the coverage alert and the tick returns `partition_low_coverage`.
A healthy system shows 30 days after each deploy. Under 14 days means no deploy and no `dq migrate partitions` ran for about two weeks. Fix: run `dq migrate partitions` with the owner DSN (or deploy).

## Rows are in a DEFAULT partition

Symptom: `system.partition_default_used`, `partition_gate.state = 'block'` for a table, writers get `partition.gate.block` (503). Postgres also refuses `CREATE TABLE ... PARTITION OF` for a range that the DEFAULT partition holds rows for, so the creator fails with a database error until the rows are moved.

No runtime role and not the owner can read a DEFAULT partition across tenants (FORCE RLS, no policy), so re-homing is a superuser procedure (outline; do it in a maintenance window, one table at a time):

1. Note the table, the range of the rows (`SELECT min(created_at), max(created_at)` as the superuser) and the gate count.
2. As the superuser, in one transaction: `LOCK TABLE <parent>_default IN ACCESS EXCLUSIVE MODE`; copy the rows to a scratch table (`CREATE TABLE scratch AS SELECT * FROM <parent>_default`); `DELETE FROM <parent>_default` (or `TRUNCATE`, which also resets the gate count).
3. Run `dq migrate partitions` as the owner: the partitions for the freed range are created.
4. Insert the scratch rows back through the parent (`INSERT INTO <parent> SELECT * FROM scratch`); they land in the new partitions. Check `tableoid::regclass` of a sample and that `partition_gate` is `open` and the count is 0.
5. Drop the scratch table, record the incident, and find why coverage ended (see the alert above).

The job never moves rows itself.

## Checks after a change

`tests/roles` (`TestU67...`, dbtest) covers the creator, the gate, the owner-only rule, the deploy-on-2026-12-22 scenario and the coverage tick.
