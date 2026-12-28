# Paste log: `ops.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `ops.yaml` | F27 section 4.1 | 2026-12-28 | the F27-I11 squash commit | not run (F28-U39) | not run (F28-U37) |

Derived call, not owner words (rule B93, lane A DECISIONS Dec 28 2026). The fragment is not a verbatim paste:

| Change | Why |
|---|---|
| `getHealthLive` (`/v1/health`) not added; F00 `getHealth` stays the liveness operation, `deep` variant unchanged | `platform.yaml` already owns the path and has a handler and tests. |
| `getHealthReady` added with `x-auth: public`, `x-permissions: [none]`, `x-cost: {base: 0}`; the 503 is the `service_unavailable` problem (the code of the platform table; the doc's `unavailable` is not in it) | Routes generator and `apperr` table. |
| `getVersion` and `VersionInfo` not added; F00 `Version` in `platform.yaml` gets the F27 fields `commit`, `built_at`, `schema_version`, `min_ui_version`, `stage`, `transports` as optional properties | Additive only: `git_sha`, `api_version`, `min_compatible_release` stay and `required` is unchanged. |
| `getInstanceHealth` not added | Stays with F25 (`billing.yaml`, `health_prober`). I11 supplies the check registry only. |
