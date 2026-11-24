# Addendum F15 (SLA and calendars feature): event amendments and additions

Source: `features/F15-sla-calendars.md` (reconciliation R12). Format and legends: `catalogs/events.md` section 3.0 (columns Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys). Emitter module `sla`. Stacks on top of `addenda/05-events.md` (which already amended `issue_sla.set`, `issue_sla.overridden`, `issue_sla.met`, `issue_sla.breached`).

Totals: **1 new event**, **7 payload amendments**, **1 projection profile (P-SLA)**, **1 job-kind mapping**. No new permission atoms (`addenda/F15-permissions.md` is not needed).

## A. New event

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `sla_calendar.recalculation_requested` | "Recalculate affected tickets" after a calendar change (hours, holidays, time zone) with `dry_run=false`; `sla` | `calendar_id, calendar_version int, open_count int, job_id` | I | — | — | job AU | N · J · AL |

## B. Payload amendments to existing rows

| Existing event | Amendment |
|---|---|
| `issue_sla.set` | `cause` enum gains `reopen_restart` (policy `reopen_behavior=restart`), `triage_reentered` (issue returned to a triage-category status), `first_customer_message` (lazy first-response start, F15 RULE-14), `reattached` (policy detached then a policy matched again). |
| `issue_sla.due_changed` | `cause` enum becomes `priority, type, recalc, calendar, tier, override, pause_rule, reopen, reattached`; payload adds `paused_total_s int, target_s int`. |
| `issue_sla.resumed` | adds `cause enum(status,filter,pause_rule,reopen,reattached,override)`; `reopen` and `reattached` carry `gap_s int` (SLA-seconds not counted). |
| `issue_sla.stopped` | `reason` enum becomes `deleted, canceled, completed, override, policy_detached, triage_declined` (`completed` = first-response/triage timer stopped without being met because the issue left the open states). Payload adds `elapsed_s int`. |
| `issue_sla.met` | adds `cause enum(first_reply,completed,triage_accepted,triage_left)`, `met_late bool` (stopped after breach), `met_at ts`. Idempotency key is `sla:{sla_id}:{epoch}:met:{stopped_at_epoch_ms}` so a reopen-resume followed by a second resolve emits again. |
| `issue_sla.at_risk` | adds `step_id?` (null for the implicit 75 % step), `implicit bool`, `catch_up bool` (fired late after an outage; notifications are suppressed when the step instant is older than 15 minutes). The `IssueSLA/high_risk` webhook `data` additionally carries `pct int` and `remaining_s int`. |
| `issue_sla.breached` | adds `catch_up bool`; webhook `IssueSLA/breached` `data` additionally carries `overdue_s int` (SLA-seconds in the timer's mode between `breached_at` and detection). |

Webhook `IssueSLA` events for issues with a `security_level_id` follow S1 section 3 (`include_restricted` opt-in), same as the other `email_message.*` rows in addendum 05.

## C. Projection profile `P-SLA` (to register in `catalogs/events.md` section 7)

| Profile | Audience | Content |
|---|---|---|
| `P-SLA` | customer and guest members, only when setting `customers.show_sla_due` is true for the issue's team (team value beats workspace value; default false) | `{ "first_response_due_at": ts \| null, "resolution_due_at": ts \| null }`. A value is non-null only while its timer `state='running'`. Never returned: pause state or reasons, breach state, steps, overrides, targets, policy name, triage timer. Attached by the customer issue serializer (05 section 7.4 row "SLA"); no customer-visible SLA event exists, realtime relies on the existing customer `issue.updated` rollup with `changed[]` containing `sla_due_at`. |

## D. Job-kind mapping

All F15 jobs (`sla.rebase_policy`, `sla.rebase_calendar`, `sla.rebase_customer`, `sla.reevaluate_pause`, `sla.reconcile`) report `job.started.kind = sla_recalc` (existing enum value) and carry the F15 job name in `params_ref.job`. `sla.rebase_calendar` and `sla.reconcile` are new names registered in F15 section 13 for 06's job registry (R18).
