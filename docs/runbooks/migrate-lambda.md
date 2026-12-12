# Runbook: the migrate Lambda actions and the contract guard

Unit F27-I19. Code: `internal/platform/migrate/lambda_handler.go`, `lambda_bootstrap.go`, `lambda_env.go`, `contract_guard.go`; wiring in `cmd/lambda/migrate_action.go`; stack in `deploy/cdk/lib/stacks/migrate-stack.ts`.

## Events
The function (`DB_PROFILE=migrate`) serves three event shapes. The `action` key selects the first; the others are unchanged.

| Event | Handler |
|---|---|
| `{"action":"up\|status\|check-contract\|bootstrap\|roles","target":0,"allow_contract":false,"release":"1.4.0"}` | direct invoke by the pipeline |
| `{"RequestType":"Create\|Update\|Delete",...}` | CloudFormation custom resource (`up`, expand only unless `Contract`) |
| `{"tick":"tick-partitions-create","due":"..."}` | the daily partition creator (`docs/runbooks/partitions.md`) |

An action event is parsed strictly: one JSON object, only the four fields above, a known action, `target` 0, `allow_contract` only with `up`, `release` as MAJOR.MINOR.PATCH (default: `APP_RELEASE`, else `RELEASE`). Anything else is `bad_event` and touches nothing. A payload with `action` and also a `RequestType` or a `tick` is `bad_event`: the tick refusals of the partition runbook are unchanged.

## Actions
- `up`: applies pending expand files and the partition step (as `migrate.Up`); with `allow_contract` it also runs contract files, each behind its gate, and refuses with `contract_blocked` before applying any file when a gate is not satisfied.
- `status`: lists every file and its state, no lock, no change.
- `check-contract`: the contract guard (below). A refusal is an answer (`"ok":false`), not an error.
- `bootstrap`: under the advisory lock, makes sure schema `platform` and `platform.schema_migrations` exist (idempotent). It does not seed instance settings or the first workspace (open item).
- `roles`: the roles bootstrap of `db-roles-bootstrap.md`.

Every failure answers with a code and fixed text: `bad_event`, `config`, `migration_locked` (the advisory lock was not won within 60 s), `contract_blocked`, `migrate_failed` (SQLSTATE and file name only), `roles_failed`.

## Contract guard
`check-contract` reads the migration ledger, the files and the row of `platform.app_releases` for the target release. A pending contract file is allowed only when every expand file it depends on is applied (a pending expand blocks it) and was introduced by a release strictly older than `min_compatible_release` of the target release. This is the gate `up` with `allow_contract` enforces, so the report and the run cannot disagree. Per file codes: `release_unknown` (no row for the release), `min_compatible_release_invalid`, `expand_not_applied`, `expand_release_not_older`.

Not done here: F27 9.3 describes listing the live Lambda alias versions and the container fleet's `/v1/version`. No part of the repository defines how the guard would read them, so `min_compatible_release` (written by the deploy once the previous release no longer runs) stands for it. Owner decision needed.

## Code asset (no packaging step yet)
The function code comes from `migrateAssetDir` (config key) or `DRAQEN_MIGRATE_ASSET_DIR`: a repository-relative directory, no `..`, holding the arm64 `bootstrap` binary plus `db/migrations` and `deploy/sql`. No packaging step builds that directory yet. A synth for `dbAccess` rds or rds-proxy without it fails by design (the message names the key and the variable); so does a directory without `bootstrap`. Only the test-only context `allowPlaceholderAsset=true` allows a stub that fails at init.


Required layout (checked at synth, matching the runtime lookup of `migrate.DefaultDir` and `migrate.DefaultRolesScript`, relative to the function root): `bootstrap` (arm64, executable), `db/migrations/modules.yaml` with the migration files, `deploy/sql/draqen_roles.sql`. A non-executable `bootstrap` or a missing file fails synth. The placeholder opt-in is the only use of the placeholder and applies only when no directory is configured.

## Event parsing
All three event shapes are scanned for duplicate keys (also differing only in case) before they are decoded, because the JSON decoder keeps the last of two equal keys and matches names case-insensitively. A duplicate is `bad_event` on the action path and a failed invocation on the custom-resource and tick paths. A CloudFormation `Delete` is checked at its top level only: below it no key is tracked at any depth (it never reads its properties, and a stack delete must not be blocked). Nesting beyond the JSON decoder limit (10,000 levels) is refused.
