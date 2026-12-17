# Paste log: `billing.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `billing.yaml` | F25 section 4.2 | 2026-12-17 | the F25-U02 squash commit (draqen-docs source `main`, section 4.2 YAML block of 864 lines, 45 operations) | not run (F28-U39) | not run (F28-U37) |

## billing.yaml (F25-U02, 2026-12-17)

Source: `features/F25-billing-plans-instance-admin.md` section 4.2 (the add-ons of 4.3 are a separate fragment, `addons.yaml`, and are not part of this unit). The paste is not verbatim: the block is re-emitted from the parsed YAML. Adaptations:

| Change | Why |
|---|---|
| `x-permission: [a]` became `x-permissions: [a]`; `getEntitlements` has `[authenticated]` (doc: "authenticated member", section 6: no atom) | B48-1, owner decision A4. Every operation has one atom, so no `x-permissions-mode` is needed. |
| `x-rate-limit-cost: N` became `x-cost: { base: N }` | Canonical object; `x-rate-limit-cost` is not accepted. Costs are the 4.1 values (1 per read, 5 per write; the webhook route 1). The doc block gives the dry run `validateLicense` cost 1; 4.1 says 5 per write, so it is 5 here (a test pins read=1, write=5). |
| `x-entitlement: [billing]` became `x-entitlement: billing`, `[core]` became `core`, absent became `null` | The generator wants a key or null. `getUsageHistory`, seats, events, workspace discounts and every `/instance/*` operation carry `null` as in the doc (the instance realm has no plan; the catalogue key `instance_admin` is not named by the doc). OPEN: the doc gates only `getBilling`, `updateBilling` and the money operations with `billing`; whether seats, events and workspace discounts also need it is not decided. |
| `x-permission: [none: signature]` of `receiveBillingWebhook` became `x-auth: signed`, `x-permissions: []`, `security: []` | Same form as the integrations edge endpoints. `[none]` is for `x-auth: public` only. |
| `/instance/*` operations got `x-auth: instance` | Section 6: console routes run in the instance realm (the generator requires non-empty atoms there, all have one). |
| `x-audit` added from the permission catalogue (`security` for `billing.manage` and every `instance.*` write atom, `log` for `billing.read`; none where the catalogue says `none`) | Section 6 audit column. Reads of the instance console follow the atom class in the catalogue. |
| Writes got `x-idempotent: true` (already in the doc, kept) and the `IdempotencyKey` parameter; `x-write-envelope: bare` on writes | Section 4.1 (Idempotency-Key 24 h on POST/PUT/DELETE); the writes return the resource itself. |
| Local `Problem`, `PageInfo`, `First`, `After` and the response `Problem` removed; references point to `common.yaml`. The local `bearer` scheme and root `security` removed | `common.yaml` owns the shared components, `_base.yaml` the default scheme. |
| Every `$ref: '#/components/responses/Problem'` became the shared response of its status (401, 402, 403, 404, 409, 422, 429, 400); added on every operation: 401, 403, 429; 402 where the operation has an entitlement other than `core`; 404 where the path has a parameter; 400 and 422 where it has a body. The 502 became the local response `BillingProviderError` (problem+json, code `billing_provider_error`) | Shared response convention of the other fragments. |
| Parameter `Id` became `BillingResourceId`; schema `Metric` became `BillingMetric` | Parameter and schema names are one global namespace: `webhooks-apikeys-oauth.yaml` owns `Id` and `sla.yaml` owns `Metric`. Other schema names clash with nothing. |
| The local `Problem.code` enum is not kept; the feature codes are listed in `info.description` | `Problem.code` is an open string in `common.yaml`. Codes: `workspace_suspended` 403, `licence_invalid` 422, `voucher_invalid` 422, `voucher_unsupported` 404, `voucher_exhausted` 409, `voucher_not_better` 409, `voucher_plan_mismatch` 422, `billing_provider_error` 502, `billing_unavailable` 404, `seat_limit_reached` 402. OPEN: the cross-cutting `x-error-codes` of `common.yaml` do not list them; a lane A task. |
| Summaries added to the operations that had none; a one-line description on each | Spectral `operation-description`. |
| Examples added on the success response of `getEntitlements`, `getBilling`, `createCheckoutSession`, `listPlansMatrix` and `getLicense` | Acceptance "mock server serves examples". They are validated against their schema by `internal/billing/contract_test.go`. |
| Flow-style descriptions with a comma or brace were quoted | The doc block did not parse as YAML (`{set: true}` inside a flow mapping). |
| Root `x-draqen-stability: designed` | No handler exists: the routes generator validates the fragment and emits no route. Remove it in the unit that builds the handlers (U09, U14). |

Readings (OPEN, owner or the handler units):
- `getEntitlements` for customers and guests returns only a boolean projection (section 6). The schema is the full response; the projection is a handler rule.
- `installLicense` takes JSON or multipart; the multipart body is kept as written.
- Atoms are checked against `catalogs-snapshot/permissions.merged.yaml`: every atom of the fragment (`billing.read`, `billing.manage`, `plan.usage.read`, `instance.workspace.manage`, `instance.plan.assign`, `instance.usage.read`, `instance.voucher.manage`, `instance.license.manage`, `instance.settings.manage`, `instance.health.read`, `instance.audit.read`) and the entitlement keys `core` and `billing` exist. No catalogue key is missing; nothing was synced.

Not done (OPEN):
- `internal/billing/api_gen.go` of the row: there is no DTO or stub generator in the repo (the same finding as `PASTE-LOG/sla.md`), and generated files are never hand-written, so no Go types are added. "Stubs compile" is covered by `go build ./...` and `dq gen --check`; the generated route table holds no billing route while the fragment is `designed`. The DTO generator and the mock server are F28 work.
- Spectral: `npx @stoplight/spectral-cli lint contract/billing.yaml` has 0 errors and 1 warning (`info-contact`, the same as every fragment; `_base.yaml` carries the contact).
