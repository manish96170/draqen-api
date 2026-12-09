# draqen.yaml examples

One file per profile (portability.md 6.3, F27-I48). Every file is validated by `go test ./internal/platform/runtimecfg` against the loader and
`contract/draqen-config.schema.json`. Hosts use reserved example domains, names such as `ACCOUNT_ID` are placeholders, and no file holds a secret.

| File | Profile |
|---|---|
| `draqen.lambda.yaml` | AWS Lambda (reference; CDK writes the environment form through F27-I64) |
| `draqen.container.yaml` | Managed containers (Cloud Run, OCI Container Instances, Azure Container Apps) |
| `draqen.vm.yaml` | Single VM, local files, key file |
| `draqen.compose.yaml` | Compose or local development with MinIO |

## Precedence

defaults of the profile (F27 20.1) < file (`DRAQEN_CONFIG`, default `/etc/draqen/draqen.yaml`; missing default file means environment only) < environment.

## Environment overrides

`DRAQEN__<SECTION>__<KEY>` sets the dotted key: `DRAQEN__QUEUE__PROVIDER=postgres`, `DRAQEN__OBJECTS__BUCKETS__FILES=dq-files`,
`DRAQEN__DB__POOL__MAX=5`. Lists are comma separated (`DRAQEN__EDGE__TRUSTED_PROXIES=10.0.0.0/8,192.168.0.0/16`). `DRAQEN_PROFILE` is an alias of
`DRAQEN__PROFILE`. An empty value counts as unset. An unknown `DRAQEN__` name is an error. No other variable is read, in particular no `PG*` and no
`DB_MIGRATE_DSN*`: the file has no owner or migrate DSN key and rejects one.

## Compiled form

`runtimecfg.Compile` turns the validated file into the variable names the code already reads (`QUEUE_MODE`, `S3_BUCKET_FILES`, `AUDIT_ANCHOR_MODE`,
`DB_APP_DSN_SSM`, `OBS_LEVEL`, ...) and the new ones of F27 20.2 (`QUEUE_PROVIDER`, `SCHEDULER_SOURCE`, `OBJECTS_*`, `KEYS_*`, `SECRETS_PROVIDER`).
A `ssm://` DSN reference becomes `DB_<ROLE>_DSN_SSM`; any other scheme becomes `DB_<ROLE>_DSN_REF` (resolver: a later unit).

## Secrets

Only references: `env://NAME`, `file:///absolute/path`, `ssm:///parameter`, `gcpsm://...`, `ocivault://...`, `vault://...`. The scheme must be the one
`secrets.provider` resolves. A password, token, key or DSN written into the file is error `inline_secret`.

## Exit code

Any error prints every problem with a code and a fix hint and the caller exits 78 (`runtimecfg.ExitConfig`).
