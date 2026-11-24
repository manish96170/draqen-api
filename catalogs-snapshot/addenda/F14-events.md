# Addendum F14 (customers feature): events, payload amendments, jobs and settings registry contributions

Source: `features/F14-customers.md`. Table format and legends are those of `catalogs/events.md` section 3.0 (columns **Event** | **Trigger · emitter** | **Payload extras · `updated_from`** | **Vis** | **WH** | **NT · RL** | **Other** | **Keys**). Emitter module: `desk` (package `internal/customers`). Everything else F14 emits or consumes already exists in `catalogs/events.md` 3.13 or `addenda/05-events.md`.

## A. New events

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `customer_fx_rates.updated` | admin saves the rate table (`PUT /v1/customers/fx-rates`) or changes `customers.currency` | `base str, as_of date, currency_count int, fx_version str, missing_for_customers int` · `updated_from {base?, fx_version}` (rate values are never in the payload) | I | — | NT: system_notice (admins, only when `missing_for_customers > 0`) | CI AU | V · W · AL |
| `customer_demand.recomputed` | job `customer.demand_reconcile` finishes a run that changed rows (nightly, or after an FX/ARR change) | `issues_changed int, customers_considered int, trigger enum(nightly,fx_change,arr_change,merge,manual), fx_version str` | I | — | — | AN | N · W · AL |

## B. Payload amendments to existing rows

| Existing event | Amendment |
|---|---|
| `customer.merged` | add `merge_id uuid`, `field_choices json?`, `skipped {domains int, contacts int}` (target-wins conflicts), `undo_until ts` (alias of the catalogue's `revert_until`, same value). |
| `customer.merge_reverted` | add `merge_id uuid`, `restored {contacts int, tickets int, requests int, members int}`, `skipped_conflicts int` (items edited after the merge that were left on the target). |
| `customer.health_changed` | add `window_days int`, `fx_version str?`, `missing str[]` (signals dropped from the score). |
| `customer.contact_added` / `customer.contact_updated` | add `source enum(manual,invite,email,import,auto_join,crm,customer_admin)` (the `customer_admin` value: added by a customer admin through `/v1/me/customer/contacts`) and `status enum(active,invited,disabled)`. |
| `customer.visibility_changed` | `scope` also covers team-level display settings: add `team_id?` and `settings_changed str[]` (keys among `customers.show_labels, customers.show_components, customers.show_sla_due, customers.show_priority, customers.show_issue_type, service_desk.show_assignee_to_customers, customers.visibility_mode, customers.hide_label_id`). |
| `customer.created` | `source` enum gains `batch_upsert` (public API path of the CRM connector interface). |

## C. Jobs (kinds) F14 adds to the 05 registry list (06 consolidates)

| Kind | Trigger | Queue | Notes |
|---|---|---|---|
| `customer.domain_verify` | `customer_domain.added` with DNS method; every 15 min for 72 h, then stops (manual re-check button) | `dq-jobs-default` | idempotent on `(customer_domain_id)`; emits `customer_domain.verified` |
| `customer.arr_rebase` | FX table change, `customers.currency` change, `arr_cents`/`currency` edit | `dq-jobs-bulk` | recomputes `customers.arr_base_cents` in batches of 1000, then enqueues `customer.demand_reconcile` and `customer.health_recompute` |
| `customer.counters_refresh` | consumer of `issue.*` and `issue_sla.*` events, coalesced per customer, delay 5 s (dedupe key `customer.counters_refresh:{ws}:{customer}`) | `dq-jobs-default` | cheap aggregate, see F14 section 8.5 |
| `customer.import_apply` | 06 import engine calls adapter kinds `customers` and `contacts` | `dq-jobs-bulk` | uses 06's `import_jobs`; no new table |

Existing 05 kinds implemented by F14 (no change): `customer.merge`, `customer.merge_finalize`, `customer.health_recompute`, `customer.demand_reconcile`, `customer.counters_reconcile`, `customer.visibility_recompute`, `customer.purge`.

## D. Settings keys (03 registry owns; F14 reads/writes through `settings.Get/Set`)

No new keys. Keys used, with the spelling of 03's registry (3.29.1; it wins over the older 05 spelling `customer.*`): `customers.visibility_mode`, `customers.hide_label_id`, `service_desk.show_assignee_to_customers`, `customers.show_labels`, `customers.show_components`, `customers.show_sla_due`, `customers.show_priority`, `customers.show_issue_type`, `customers.currency`, `customers.fx_rates` (`{"v":1,"base":"USD","rates":{"EUR":0.92},"as_of":"2026-11-01"}`), `customer_merge.undo_days`.

## E. Idempotency keys (catalogue letters)

`customer_fx_rates.updated`: `V` (`fx:{workspace_id}:{fx_version}`). `customer_demand.recomputed`: `N` (`demand:{job_id}`). Merge events keep 05's `N` key `customer_merge:{merge_id}:{state}`.
