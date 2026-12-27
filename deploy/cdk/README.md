# deploy/cdk

CDK app (TypeScript) for F27. This is the scaffold (F27-I01): a validated config schema and empty stacks. No resources, no deploy.

## Commands (from the repo root)

```
make cdk-install   # npm ci from package-lock.json
make cdk-test      # tsc --noEmit and jest
make cdk-synth     # cdk synth -c env=all (offline)
```

Or in this directory: `npx cdk synth -c env=dev`. Synth never calls AWS and needs no credentials.

## Config: the environment map

`config/environments.json` is the environment-to-account map (owner decision B50-2: any number of accounts, one or many stacks per environment, default one account). It replaces the per-stage files of the F27 row, because a map has to be validated as a whole.

```json
{
  "default": "dev",
  "environments": {
    "dev": {"stage": "dev"},
    "prod": {"stage": "prod", "accountId": "...", "stackLayout": "single"}
  }
}
```

Environment names are free (`dev-pr-12`, `eu-prod`, ...): lowercase letters, digits and hyphens, starting with a letter, 20 characters at most. They appear in stack names `dq-<name>-*`. `stage` (`dev`, `staging`, `prod`) is the class that drives policy such as the removal policy.

| Key (per environment) | Values | Default |
|---|---|---|
| `stage` | `dev`, `staging`, `prod` | required |
| `accountId` | 12 digits, never committed | unset (see Accounts) |
| `primaryRegion` | e.g. `us-west-2` | `us-west-2` (cdk.json) |
| `secondaryRegions` | regions, no duplicates, not the primary | `[]` |
| `stackLayout` | `split`: stacks `dq-<name>-security`, `-data`, `-compute`; `single`: one stack `dq-<name>-all` | `split` |
| `tags` | extra tags; keys with prefix `aws:` or `dq:` (any case) are reserved | `{"owner":"draqen"}` from cdk.json |

The whole map is validated at load time and every problem is reported together: at least one environment, a `default` that exists, unique names (a duplicate JSON key fails), name and region and account formats, unknown keys. Merge order, lowest to highest: `cdk.json` `context.draqenDefaults`, the environment entry, `-c` flags. `tags` merge key by key.

Select with `-c env=<name>` (alias `-c stage=<name>`, the form in the F27 row); without it the `default` environment is used; `-c env=all` synthesizes every environment. Flags `accountId`, `primaryRegion`, `stackLayout` and `secondaryRegions` (comma separated) apply to one environment, not to `all`.

## Accounts

No account id is stored in this repo. For each environment the account is, in order: the entry's `accountId` (or `-c accountId=...` for the selected one), then `DRAQEN_ACCOUNT_ID_<NAME>`, then `DRAQEN_ACCOUNT_ID` for all environments. `<NAME>` is the environment name in upper case with hyphens as underscores: `dev` is `DRAQEN_ACCOUNT_ID_DEV`, `dev-pr-12` is `DRAQEN_ACCOUNT_ID_DEV_PR_12`.

- Default: no account set, or one shared account. Stack names carry the environment name, so every environment fits in one account without a collision.
- Several accounts: give each environment its own account. Any number works.
- With no account the stacks are environment-agnostic. They synth, and later units refuse to deploy until an account is set. `CDK_DEFAULT_ACCOUNT` is deliberately not read, because the CLI fills it by calling STS.

## Layout

`bin/draqen.ts` (entry), `lib/app.ts` (stacks), `lib/config/` (schema, json, environments, load), `lib/shared/` (naming, tags, removal policy), `lib/stacks/`, `test/`. Later F27 units add constructs here; `lib/shared/aspects` is still empty.

## Constructs

### PartitionTickSchedule (`lib/constructs/partition-tick-schedule.ts`)

The daily EventBridge Scheduler schedule for the partition creator (`docs/runbooks/partitions.md`, "The scheduled owner job"). It creates an `aws-scheduler` Schedule (cron, UTC, flexible window OFF), a dead-letter SQS queue (SQS-managed encryption, 14 days) and, through `LambdaInvoke`, a role that may only call `lambda:InvokeFunction` on the given function and `sqs:SendMessage` on the queue. Names come from `resourceName` (`dq-<env>-partition-tick`, `-partition-tick-dlq`); pass `tags: standardTags(config)` and they are applied to the queue and the role (the construct creates its own role; the Schedule resource itself has no tags property in CloudFormation).

```ts
new PartitionTickSchedule(this, 'PartitionTick', {
  config,                          // needs config.name
  migrateFunction,                 // lambda.IFunction of the migrate profile (DB_PROFILE=migrate)
  // hourUtc: 3, minuteUtc: 15,    // defaults, a quiet hour
  // retryAttempts: 3, maxEventAge: Duration.hours(2),
});
```

The payload is `{"tick":"tick-partitions-create","due":"<aws.scheduler.scheduled-time>"}`; the scheduler fills `due` with the slot time (RFC 3339, UTC), which is what `adapters.ParseTick` requires. The migrate stack wires it (see below).

### Storage stack (`lib/stacks/storage-stack.ts`, F27-I07)

Stack `dq-<env>-storage` (inside `dq-<env>-all` with the single layout): the five buckets of F27 6.3 named `dq-<env>-<account>-<purpose>`: `files` (versioned, noncurrent 30 d, CORS from `corsOrigins`), `exports` (14 d expiry), `mail` (Standard-IA after 30 d; SES may write `raw/*` for this account and the rule set `dq-<env>-inbound`), `audit` (Object Lock at creation: governance 1 d in dev and staging, compliance 365 d in prod; deny of delete, lock change, governance bypass and policy change for everyone except the role `dq-<env>-breakglass`, which this unit does not create; the policy-change deny also exempts the CDK bootstrap `cfn-exec-role`, an intentional deviation from the spec so later deploys can update the policy) and `site` (SSE-S3). All block public access, require TLS and use SSE-KMS with a bucket key (data key, audit key; the AWS managed key with `kmsMode aws-managed`). RETAIN outside dev; only dev empties buckets on destroy (never the audit bucket). The write grant of `worker-jobs` on `anchors/*` is an identity policy that F27-I09 adds.

### Messaging stack (`lib/stacks/messaging-stack.ts`, F27-I08)

Stack `dq-<env>-messaging` (inside `dq-<env>-all` with the single layout): 22 queues and DLQs (`QueuePair`, SSE-SQS so no KMS key is needed, TLS only, 4 days, DLQ 14 days, redrive 5 or 3, visibility timeout max(spec, function timeout)), `events-audit-siem.fifo` when `siemSink` is set, schedule group `dq-<env>` with the eight tick schedules (`TickSchedules`), and the scheduler DLQ `dq-<env>-scheduler-dlq`. The tables are `lib/config/queues.ts` and `lib/config/ticks.ts`; `test/queues.test.ts` compares them with `catalogs-snapshot/events.md` and the Go sources, so they cannot drift (there is no `dq gen queues` command yet). The schedules invoke alias `live` of function `dq-<env>-scheduler` by name; the compute unit creates it. The payload is `{"schedule":"<schedule>","ticks":[...],"due":"<scheduled time>"}`. `ticks` holds only registered `tick-*` names; job kinds (`system.daily`, `usage.rollover`, ...) never travel in it, they are dispatched by the tick from `job_schedules` or by the named batch tick (`tick-10m`, `tick-daily-0330`, `tick-weekly`, each listed under its own name).

### Security stack (F27-I03)

`SecurityStack` (`dq-<env>-security`, or `dq-<env>-all` with the single layout) holds `KmsKeys` (keys `data`, `audit`, `app`, aliases `alias/dq-<env>-<purpose>`, rotation on, multi-Region primary when `secondaryRegions` is set, none when `kmsMode` is `aws-managed`), `PermissionBoundary` (`dq-<env>-lambda-boundary` and `dq-<env>-ci-boundary`, both deny the F27 section 10.2 list), `AlarmTopic` (`dq-<env>-alarms`, SSE, TLS only, one email subscription per `alarmEmails` entry) and `CiDeployRole` (`dq-<env>-ci-deploy`, GitHub Actions OIDC, `aud` `sts.amazonaws.com`, exact `sub` values; created only when `ciRepository` is set).

New config keys: `kmsMode` (`cmk` | `aws-managed`; default `cmk` for stage prod, else `aws-managed`), `alarmEmails` (default `[]`), `ciRepository` (`owner/name`, no wildcard) and `ciOidcProviderArn` (reuse the account's one GitHub OIDC provider instead of creating it; set it on all but one environment sharing an account).

### Network stack (F27-I04)

`NetworkStack` (`dq-<env>-network`, or inside `dq-<env>-all` with the single layout) exists only when `networkMode` is not `none`. It holds the VPC (`vpcCidr`, default `10.0.0.0/20`, RFC 1918, /16 to /20), two AZ, three subnet tiers (`public`: the NAT only; `private-egress`: Lambda, default route to the NAT instance; `isolated`: RDS, no route out), the S3 gateway endpoint on the private-egress and isolated route tables, one security group per tier (`SecurityGroups`: `nat` takes traffic from the private-egress subnets only, `app` may leave on 443, 465, 587 and 993, `db` takes PostgreSQL from `app` and sends nothing; `db` only with `rds` or `rds-proxy`) and the NAT instance (`NatInstance`): ASG `dq-<env>-nat`, min = max = 1, t4g.nano arm64 AL2023, IMDSv2 required, EC2 health check, Elastic IP. A new instance repairs itself in user data (source/dest check off, takes the Elastic IP, replaces the default route of the private-egress tables); its role holds only those four EC2 actions, scoped by route table, allocation id and instance tags. Runbook for the termination test: `docs/runbooks/network-nat-selfheal.md`.

New config keys: `natAmi` (optional AMI pin), `dbAccess` (`neon` default, `rds`, `rds-proxy`), `networkMode` (`none` | `vpc-nat-instance`; default `none` with neon, `vpc-nat-instance` otherwise), `forceVpc` (neon with a NAT instance, RULE-14) and `vpcCidr`. With `dbAccess` `neon` (the default) no network stack and no VPC resource exists. Not in this unit: the `NatStatusCheckFailed` alarm, the HA profile (NAT per AZ), `vpc-privatelink`, `vpc-nat-gateway`, flow logs (off by default per the cost table), interface endpoints.

Network ACL (F27 10.4): `PrivateEgressAcl` guards the private-egress subnets because security groups cannot deny. Outbound, in order: 5432 to the isolated subnets, everything else to them denied, link-local `169.254.0.0/16` denied, the ports 443, 465, 587 and 993 inside the VPC CIDR, all RFC 1918 ranges denied (so private ranges outside the VPC CIDR are unreachable), then those four ports to the internet. Inbound: ephemeral return traffic (TCP 1024-65535) from the VPC and the internet, RFC 1918 outside the VPC denied. The security groups say the same where they can: `app` leaves only on the four ports and on 5432 to `db`. The isolated tier keeps the default ACL (the doc names no rule for it; open).

AMI drift: `natAmi` (an `ami-` id, arm64 AL2023) pins the NAT image. Unset, the launch template reads the latest AL2023 arm64 SSM parameter, which CloudFormation resolves on every deploy, so a stack update can replace the NAT instance with a newer image (a short NAT outage, see the runbook). Policy: pin `natAmi` on staging and prod after the user data was tested on that AL2023 release; bump it deliberately.

### Data stack (F27-I05)

`DataStack` (`dq-<env>-data`, or inside `dq-<env>-all` with the single layout) holds the RDS instance for `dbAccess` `rds` and `rds-proxy`. With `neon` (the default) it creates nothing and `dq-<env>-data` stays an empty placeholder in both layouts. It needs the network stack (isolated subnets, `db` security group) and takes the `data` key (kmsMode `cmk`) and the alarm topic from the security stack.

- `PgInstance` (`lib/constructs/pg-instance.ts`): PostgreSQL 16, gp3, storage encrypted (`data` key with `cmk`, else the RDS managed key), IAM database authentication on, not publicly accessible, isolated subnet group, auto minor upgrade, backup window 04:30-05:30 UTC, `postgresql` and `upgrade` logs to CloudWatch Logs, generated master credentials (`Credentials.fromGeneratedSecret`: Secrets Manager creates the password, nothing reads it) and an RDS event subscription (backup, failure, failover, low storage, maintenance) to the alarm topic. Without a CMK the alarm topic uses `alias/aws/sns`, whose policy cannot trust RDS, so the construct then creates a TLS-only topic `dq-<env>-rds-events` with the `alarmEmails` subscriptions.
- `PgParams` (`pg-params.ts`): parameter group `dq-<env>-pg16` with `rds.force_ssl=1`, `max_connections` (the RDS default formula for the class, 225 on t4g.small, unverified: read `SHOW max_connections` after the first deploy), `shared_preload_libraries=pg_stat_statements`, slow statement and lock wait logging. Extensions (pgvector, pg_trgm, citext, ...) are created by migrations.
- `db-access.ts`: what each `dbAccess` value builds and the settings defaults. `rds-proxy` builds the same instance; the proxy itself and its secrets are F27-I06.
- `connection-budget.ts`: the F27 10.3 table as a pure function. Synth fails with the table when instances x pool size plus the 15 reserve exceed 90 percent of `max_connections` (RULE-5). Not applied with `rds-proxy`.

Profiles: `backupProfile` `standard` (default) is single-AZ with 7 day backups; `ha` is Multi-AZ with 14 day backups. Deletion protection is on outside dev; outside dev the removal policy is Snapshot (final snapshot), dev is Delete. New config keys, all optional: `dbInstanceClass` (`t4g.small`), `dbStorageGb` (50, autoscale to 4x), `backupProfile`, `apiReservedConcurrency` (40).

Not in this unit: RDS Proxy (I06), the DB alarms (I20), cross-region replica and backup replication (I33), snapshot copy, Enhanced Monitoring and Performance Insights (observability level `full`, I20), rotation of the master secret (the RDS-managed rotation of F27 10.5 is not enabled here), the SSM parameters for `DB_HOST` and friends (I09). `DB_AUTH=iam` still fails closed in the Go code (`iam-unsupported`, `docs/runbooks/db-roles-bootstrap.md`): the instance has IAM authentication enabled so the database side is ready, but until the Go side supports it the roles stay on password authentication.

### Migrate stack (F27-I19)

`MigrateStack` (`dq-<env>-migrate`, or inside `dq-<env>-all` with the single layout) exists for `dbAccess` `rds` and `rds-proxy`, after the data stack. `dbAccess` neon has no migrate function here: its shape (no VPC, DSN from SSM) belongs to F27-I70.

- Function `dq-<env>-migrate`: arm64, `provided.al2023`, 1024 MB, 900 s, **reserved concurrency 1**, private-egress subnets behind the `app` security group (which the network stack lets reach the db group on 5432), `DB_PROFILE=migrate`. It always connects directly, also in `rds-proxy` mode.
- Settings by reference only: `DB_MIGRATE_DSN_SSM=/draqen/<stage>/db/dsn-direct`, `DB_BOOTSTRAP_DSN_SSM=/draqen/<stage>/db/dsn-bootstrap`, `DRAQEN_ROLE_SECRET_REFS=<role>=ssm:/draqen/<stage>/db/role/<role>,...`. Nothing here creates those parameters (I09 and the operator do); the role reads only these exact names (no wildcard), `kms:Decrypt` on the `app` key with `kmsMode` cmk, and its own log group. It has the Lambda permissions boundary.
- Actions (direct invoke): `{"action":"up|status|check-contract|bootstrap|roles","target":0,"allow_contract":false}`; custom-resource and tick events keep their path. See `internal/platform/migrate/lambda_handler.go`.
- `PartitionTickSchedule` targets this function (daily 03:15 UTC, `tick-partitions-create`), with an alarm `dq-<env>-partition-tick-dlq-depth` (DLQ not empty) to the alarm topic.
- Code asset: `migrateAssetDir` (config key, or the environment variable `DRAQEN_MIGRATE_ASSET_DIR` when the entry sets none) names a directory relative to the repository root, without `..`. It must hold the arm64 `bootstrap` binary (`make build-arm64` makes `bin/lambda/bootstrap`), executable (`chmod +x`), plus `db/migrations/` (with `modules.yaml`) and `deploy/sql/draqen_roles.sql`; synth fails naming the missing path. **No packaging step exists yet**, so a deploy without it fails by design: with `dbAccess` `rds` or `rds-proxy` and no directory, `cdk synth` fails with a message naming the key and the variable, and a directory without `bootstrap` fails too. Only the test-only CDK context `-c allowPlaceholderAsset=true` (used by the jest tests) lets the stack use `assets/migrate-placeholder`, a stub that fails at init and can never run. The default CI synth (`-c env=all`) uses neon environments, which have no migrate stack. The deploy-time `up` custom resource belongs to I21 and I22.
