# Partitions: who creates them, how to watch them, what to do when rows reach DEFAULT

Owner: platform (F00-U67). Code: `internal/platform/partitions`, `internal/platform/migrate/partitions.go`. Roles: `internal/platform/partitions/ROLES-GRANTS.md`.

## The dates that matter

- The bootstrap partitions of the daily tables `outbox` and `consumer_inbox` end on **2026-12-23** (the last partition covers that day; the range ends 2026-12-24 00:00 UTC).
  From 2026-12-24 a row lands in the DEFAULT partition unless the creator has run.
- The bootstrap partitions of the monthly tables end in 2027-02.
- Nothing is deployed yet, and the creator now runs in every deploy, so the first deploy extends coverage to the horizon (30 days for daily tables, 3 months for monthly).

### Gap found on 2026-12-25 (F00-B97) and how it is closed

- **Evidence.** On a database built from the migration files alone, with the clock at 2026-12-25, `partitions.Coverage` reports `outbox` and `consumer_inbox` with 0 days ahead (`Low`), and nothing covers today; all monthly tables with bounded partitions have 65 days, the DEFAULT-only monthly tables (`issue_events`, `planning_events`, `kb_search_log`, `doc_updates`, `dashboard_schedule_runs`, `daily_*`, `sla_stats_daily`) have none.
- **Root cause.** The files seed partitions only up to the end of the bootstrap window (rule H: no later month is written into a base file). A deployed environment gets the rest from the creator, which `migrate.Up` runs after the files. The scheduled owner job is intended to run the creator daily once the migrate Lambda packaging and deployment path exist (F27-I19 packaging, F27-I21); until then coverage only grows at a deploy. The test template (`internal/platform/testkit`) applied the files but not the creator, so every clone had no partition for today and writes went to the DEFAULT partition from 2026-12-24 on (the same class of failure as the earlier red main).
- **Fix.** The template now runs the creator (`Creator.BoundedOnly`: the owner step of a deploy without the rule H bootstrap of DEFAULT-only tables) right after the files, so a clone has coverage from the day it was built for `outbox`, `consumer_inbox` and the other tables with bounded partitions. DEFAULT-only tables stay as the files make them: their owners' suites do not expect partitions there. No migration file was added: a file that creates the days 2026-12-24 to 2027-01-31 collides with the tests that assert the bootstrap window and the creator's own output (ten `TestU67*` failures were reproduced and the file was dropped), and a file cannot know the date a database is deployed on. The deploy path is the creator, not a file.
- **Dependency, not built here.** The scheduled job between deploys needs the migrate Lambda to be deployable: the code asset of the migrate function and the migrate stack wiring `PartitionTickSchedule` are F27-I19 (packaging is still missing, see `deploy/cdk/README.md`), and the compose and container image path that runs `dq migrate partitions` from a scheduler is F27-I21. Until both exist, only a deploy extends coverage, and `tick-partitions` (coverage alert under 14 days) is the backstop.

## Who runs the creator

Creating a partition needs the table owner (`draqen_migrate` or `draqen_owner`); a definer function cannot do it and no runtime role can. The creator therefore runs where the owner connection is:

- `migrate.Up` runs it after the migration files, on the same owner connection. `dq migrate up`, the Lambda custom-resource profile and `MIGRATE_ON_BOOT` all end in `migrate.Up`, so **every deploy extends coverage before the app starts**.
- It runs even when no file is pending. It is idempotent (one advisory lock per table, existence checked again under it), skips quietly when `partition_registry` does not exist yet, and has a time budget (two minutes).
- A failure **fails the migrate run** (fail closed) with the code `partition_step_failed` and the coded cause: `partition_lock_timeout` (the table lock was not granted; retry), `partition_bounds_mismatch` (a relation of the expected name exists with other bounds; a person must fix it), or the database error.
- `dq migrate partitions` runs only this step (DSN from `DB_MIGRATE_DSN`, the owner role). It is allowed in every stage, like `up`.

### Tables that start with only their DEFAULT partition (rule H)

A base migration registers a partitioned table with its DEFAULT partition only and writes no month (`issue_events`, `planning_events`, `kb_search_log` and others). The creator bootstraps such a table on the next run: the registry row of the DEFAULT partition has the infinite range, so the table is read as "DEFAULT only" and gets the current period and the horizon (monthly: this month and three more; daily: today and 30 days) with the same lock, grants, ENABLE and FORCE RLS and registry rows as every other partition. The period comes from `partition_registry.period` (`day` or `month`, migration `20261211020900`); a registration that leaves it NULL is monthly, so a daily table must register its DEFAULT partition with `period = 'day'`. A table with any bounded registry row keeps reading its period from the width of its newest partition.

If the DEFAULT partition already holds rows of a range to create, Postgres refuses the partition. The creator reports `partition_default_has_rows` (the run fails, nothing is created for that table, no row is moved or lost; the gate alert `system.partition_default_used` is already raised for the table). Re-home the rows (next section), then run the creator again.

### The scheduled owner job (between deploys)

Deploys can be weeks apart, so the same step also runs on a schedule, **daily**, by an owner job. The runtime roles cannot do it, so it never runs in the scheduler or worker process (those hold no owner DSN):

- **Lambda (EventBridge Scheduler):** target the function of the migrate profile (`DB_PROFILE=migrate`, the one the deploy's custom resource calls) with the payload `{"tick":"tick-partitions-create","due":"<RFC 3339 slot>"}` (the shape of every other tick, `adapters.TickEvent`). The function runs `migrate.Partitions` and answers `{"Created": n, "Existing": n}`. Any other tick name, a missing or bad `due`, or a payload that also carries a custom-resource `RequestType` is refused without touching the database. A failure fails the invocation, so the scheduler retries; the job is idempotent, so a retry or a duplicate is harmless.
- **Container, VM, local:** run `dq migrate partitions` from the platform's scheduler (cron, a Kubernetes CronJob, a systemd timer) once a day, with `DB_MIGRATE_DSN` in that job's environment only. Exit code non-zero means the step failed (same codes as above).

- **CDK:** the construct `PartitionTickSchedule` (`deploy/cdk/lib/constructs/partition-tick-schedule.ts`, props in `deploy/cdk/README.md`) defines this schedule: daily 03:15 UTC (props `hourUtc`, `minuteUtc`), `due` set by the scheduler from `<aws.scheduler.scheduled-time>`, 3 retries within 2 hours, a dead-letter queue, a role that can only invoke the function and send to that dead-letter queue. The migrate stack (`deploy/cdk/lib/stacks/migrate-stack.ts`, F27-I19) wires it against the migrate function and adds the alarm `dq-<env>-partition-tick-dlq-depth` on the dead-letter queue.

Cadence: daily is far inside the 14-day alert threshold and cheap (the step reads the registry and creates nothing when coverage is full). The `tick-partitions` coverage alert below is the backstop when this job stops.

## The alerts

`tick-partitions` (every minute, the system role, registered in `cmd/scheduler`) runs `gate.GateTick` (package `partitions/gate`): the write gate report and `ReportCoverage`, then raises the alerts after its read-only transaction has ended.

- **Rows in a DEFAULT partition.** For every blocked table the tick calls `ops.raise_partition_default_used(table)` (a definer function, `draqen_system` only, migration `20261210010000`). It writes the instance event **`system.partition_default_used`** (no workspace, action `alarm_only`, `row_count` and `since` read from `partition_gate`, so a caller cannot forge them) into the outbox, **once per table and UTC day** (idempotency key `system.partition_default_used:{table}:{day}`); the minute tick does not repeat it. The audit consumer and any alert route read it from the outbox like the lag alert. `oldest_created_at` is null: no role can read a DEFAULT partition across tenants, so the oldest row is not known. A failed write fails the tick.
- **Low coverage.** For every daily table with fewer than **14** whole days of partitions ahead of now the tick returns `partition_low_coverage` naming the table and the days left (the scheduler reports a failed tick; no event is defined for it in the catalogue). A healthy system shows 30 days after each deploy or owner job run. Under 14 days means neither a deploy nor the scheduled owner job ran for about two weeks. Fix: run `dq migrate partitions` with the owner DSN, then find out why the job stopped.

## Rows are in a DEFAULT partition

Symptom: `system.partition_default_used`, `partition_gate.state = 'block'` for a table, writers get `partition.gate.block` (503). Postgres also refuses `CREATE TABLE ... PARTITION OF` for a range that the DEFAULT partition holds rows for, so the creator fails with a database error until the rows are moved.

Re-home the rows with **`dq migrate rehome <table>`** (owner DSN in `DB_MIGRATE_DSN`; library: `migrate.Rehome`, `partitions.Creator.Rehome`). One table at a time, no superuser needed:

1. One transaction takes the table's advisory lock (the creator waits for it) and `ACCESS EXCLUSIVE` on the parent table.
2. It lifts `FORCE ROW LEVEL SECURITY` on the DEFAULT partition (the owner cannot read it otherwise), copies every row to a temporary table, and empties the DEFAULT partition with `TRUNCATE`; the trigger of the TRUNCATE resets the gate count, which also clears a stale count left by the migration's guess.
3. For every day (daily tables) or month (monthly tables) the rows fall in, it creates the missing partition exactly as the creator does (RLS enabled and forced, grants of the parent, registry row) or reuses an existing one, and inserts the rows straight into it, lifting FORCE on that partition for the insert only.
4. It checks that the number of rows inserted equals the number copied, restores FORCE on the DEFAULT partition and checks that the gate count is 0. Any error rolls back the whole transaction: nothing moves, nothing is lost.

Output: the partitions created and `rehome <table> moved <n> existing <n>`. The gate clears in the same transaction. More than 400 new partitions are refused (`partition_rehome_too_wide`): rows that scattered are a sign of something else, and a person decides.

Concurrency, as built and tested (`TestU67RehomeWithConcurrentInserts`): writers to the table **queue behind the move** (they wait on the table lock, they are not refused and no acknowledged row is lost); after the commit they route into the new partitions. Writers to other tables are not affected. The wait is as long as the copy, so run it for a table with many rows in a quiet period; the lock itself is requested under `lock_timeout` (2 s, three retries), so a long-running transaction on the table makes the command fail cleanly with `partition_lock_timeout` instead of blocking everyone. The whole move is one transaction, so a table with tens of millions of rows in DEFAULT needs a maintenance window (not a case this job was sized for: the DEFAULT partition is an alarm state, not storage).

After it: check `tableoid::regclass` of a sample row as the owner or a superuser, that `partition_gate` is `open` with count 0 (the next minute's tick does not alert again), record the incident, and find why coverage ended (see the alerts above). Re-homing never runs by itself and is not part of the scheduled job.

## Checks after a change

`tests/roles` (`TestU67...`, dbtest) covers the creator, the gate, the owner-only rule, the deploy-on-2026-12-22 scenario, the coverage tick, the re-homing (daily and monthly tables, no loss, stale gate count, concurrent inserts, non-owner refused) and the alert through the outbox. `cmd/lambda` tests the scheduled owner job.

## Dropping expired partitions (F00-B97)

The owner step `dq migrate partitions` (and the scheduled tick that runs it) creates ahead and then drops, on the same owner connection. `migrate.Up` never drops. No new privilege, grant or definer function exists: `DROP` needs the table owner, as creating does. Drops are irreversible.

- **Rule.** A partition is dropped only when `range_to <= now - declared retention`: class S fixed days (`outbox` 7, `consumer_inbox` 2, `change_log` 30, `sync_log` 30), class M 90. The DEFAULT partition is never dropped. **Class L, and any class S table not in that list, has no declared retention and is refused** (logged once, kept): L is by plan or product rule and no source for it exists in code. Fail closed.
- **Operator toggle.** `DRAQEN_PARTITION_AUTODROP` in the environment of the owner job: unset or `on` = automatic drop (default); `off` = create only, drops are manual; any other value fails the run closed (nothing dropped, error `partition_autodrop_invalid`). Creating ahead runs in every case. Every observed change is recorded in `partition_job_log` (`kind = 'toggle'`, previous and new value) and printed as a `partitions notice` line. An in-app admin write path for the toggle needs a decision (a runtime role would need a new write privilege) and is a follow-up.
- **Alert window.** The first time any partition is droppable in an environment the job writes one `first_notice` row (the alert: it is in the job output and the log). **No partition of any table is dropped until 7 days after that notice**; until then they are reported as pending. With the toggle `off` no notice is written. **A flip from `off` (or an invalid value) back to `on` writes a new notice and restarts the 7 days**: the window is counted from the latest notice, so a long-off environment never drops on the day it is switched on. A partition or table that is already gone is recorded as dropped (not an error); two overlapping runs are serialised by an advisory lock. If `partition_job_log` is missing (migration not applied) the run says so in its notices and drops nothing. **All times of a drop decision (the 7 days, the retention boundary, the logged times) are the database's `transaction_timestamp()`, never the host clock**, so a host clock that jumps forward cannot shorten them. If the host clock and the database clock differ by more than 5 minutes the run drops nothing, logs a `refused` row (`environment:clock_skew`) and fails with `partition_clock_skew`: check the clocks of the job host and the database.
- **Legal hold.** Spec 14.3 requires copying the rows of held workspaces to `<table>_held` before a drop. Neither `workspaces.legal_hold` nor the copy-out exists in code, so the default `HoldChecker` cannot rule a hold out and **refuses every drop** (`partition_hold_unevaluable`) until a real checker is wired in. Until then the job notices and refuses but never drops: this is deliberate.
- **DEFAULT partition catch-all rule.** Rows in a DEFAULT partition: (1) alert (`system.partition_default_used`, write gate), (2) re-home them (`dq migrate rehome <table>`), (3) only then may anything be dropped; the DEFAULT partition itself is never dropped, and the 7 day alert window above applies before the first real drop in an environment.
- **Record.** `partition_job_log` is owner-only (no grant to any role): toggle flips, first notice, refusals.
