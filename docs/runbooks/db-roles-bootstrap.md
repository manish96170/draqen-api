# Runbook: DB roles bootstrap (`dq migrate up -bootstrap`)

Unit F27-I02. The bootstrap runs `deploy/sql/draqen_roles.sql` as a CREATEROLE principal, sets the login-role credentials, then the migrations run.

## Inputs
- `DB_BOOTSTRAP_DSN`: direct DSN of the CREATEROLE principal (`draqen_owner` on Neon). Never a runtime role.
- `DRAQEN_ROLE_SECRET_REFS`: `draqen_app=env:DRAQEN_APP_PW,draqen_system=file:/run/secrets/system`. References only. An `env:` name must start with `DRAQEN_` or `DQ_` (never `PG*`, `DB_MIGRATE_DSN*` or `AWS_*`); a `file:` path must be a regular file (no symlink), mode 0400 or 0600, at most 4096 bytes.
- `dq migrate up -bootstrap-plan` prints the steps without connecting.

## Where the credential shows up
The password is turned into a SCRAM-SHA-256 verifier in the process and only the verifier is sent (`ALTER ROLE ... PASSWORD 'SCRAM-SHA-256$...'`). The plaintext never reaches the server. The verifier is still part of the statement text, so it appears in the PostgreSQL server log when `log_statement` is `ddl` or `all` (or `log_min_error_statement` catches a failure). The CREATEROLE principal cannot `SET log_statement` for its own session, so the bootstrap cannot suppress this.

Guidance:
- Use generated, high-entropy secrets (at least 32 random bytes, for example base64 of `openssl rand 32`). A verifier of a strong secret cannot be reversed in practice; a weak one can be attacked offline from the log. The bootstrap only enforces 16 to 256 printable ASCII characters and refuses a repeated single character.
- Restrict access to the server logs and to log shipping destinations.
- Rotate the secret (change the reference value and rerun) on any suspicion that a log was exposed. Every run sets a fresh salt.

## Console role draqen_instance
`deploy/sql/draqen_roles.sql` creates `draqen_instance` (LOGIN, NOINHERIT, no membership, no BYPASSRLS) for the instance console. It cannot read tenant tables; its only grant is SELECT on `instance_health_state` (billing migration `20261218020100`, skipped where the role is absent). Like the other login roles it is created without a password and is listed in `LoginRoles` and the CDK `LOGIN_ROLES`, so the bootstrap expects a secret reference for it. The password and the bootstrap order are open owner decisions of F27-I02.

## Not covered (open owner decisions)
`DB_AUTH=iam` (`rds_iam` grant) is refused with `iam-unsupported`; `ALTER DATABASE ... SET draqen.migration_roles` and the single `GRANT draqen_definer` for a non-standard owner stay manual (see the header of `deploy/sql/draqen_roles.sql`).

## In the migrate Lambda (F27-I19)
The direct invoke `{"action":"roles"}` runs the same bootstrap. The principal DSN comes from `DB_BOOTSTRAP_DSN` or the SSM parameter named by `DB_BOOTSTRAP_DSN_SSM`; the role secrets from `DRAQEN_ROLE_SECRET_REFS` with `ssm:/name` references (read through the function's own role, only for the actions that need them). A failure answers with a code (`config`, `roles_failed`) and fixed text, never a DSN or a secret. `DB_AUTH=iam` is still refused.
