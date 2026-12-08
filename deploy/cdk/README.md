# deploy/cdk

CDK app (TypeScript) for F27. This is the scaffold (F27-I01): a validated config schema and empty stacks. No resources, no deploy.

## Commands (from the repo root)

```
make cdk-install   # npm ci from package-lock.json
make cdk-test      # tsc --noEmit and jest
make cdk-synth     # cdk synth for dev, staging, prod (offline)
```

Or in this directory: `npx cdk synth -c stage=dev`. Synth never calls AWS and needs no credentials.

## Config

`config/<stage>.json` (stage is `dev`, `staging` or `prod`). Merge order, lowest to highest: `cdk.json` `context.draqenDefaults`, `config/<stage>.json`, `-c key=value`. Unknown keys and invalid values fail synth with a list of problems (schema: `lib/config/schema.ts`, zod).

| Key | Values | Default |
|---|---|---|
| `stage` | `dev`, `staging`, `prod` | required (`-c stage=...`) |
| `accountId` | 12 digits | unset: see below |
| `primaryRegion` | e.g. `us-west-2` | `us-west-2` (cdk.json) |
| `secondaryRegions` | list of regions, no duplicates | `[]` |
| `stackLayout` | `split` (stacks `dq-<stage>-security`, `-data`, `-compute`) or `single` (`dq-<stage>-all`) | `split` |
| `tags` | extra tags; keys with prefix `aws:` or `dq:` are reserved | `{}` |

Only `stage`, `accountId`, `primaryRegion`, `stackLayout` and `secondaryRegions` (comma separated) can be set with `-c`.

## Accounts (B50-2)

The AWS layout is configuration. Every stage has its own account setting, so any number of accounts works, and each stage may use one or many stacks.

- Default: one account for all stages. Stack names carry the stage (`dq-dev-*`, `dq-prod-*`), so they do not collide.
- Several accounts: give each stage its own account. No account id is stored in this repo. Set it in `config/<stage>.json`, with `-c accountId=...`, or through the environment: `DRAQEN_ACCOUNT_ID_<STAGE>` (for example `DRAQEN_ACCOUNT_ID_PROD`) first, then `DRAQEN_ACCOUNT_ID` for all stages.
- With no account the stacks are environment-agnostic. They synth, and later units refuse to deploy until an account is set. `CDK_DEFAULT_ACCOUNT` is deliberately not read, because the CLI fills it by calling STS.

## Layout

`bin/draqen.ts` (entry), `lib/app.ts` (stacks), `lib/config/` (schema, load), `lib/shared/` (naming, tags, removal policy), `lib/stacks/`, `test/`. Later F27 units add constructs here; `lib/constructs` and `lib/shared/aspects` are still empty.
