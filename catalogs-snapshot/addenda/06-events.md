# Addendum 06: events added by `data-model/06-automation-integrations-platform.md`

Same table format as `catalogs/events.md` section 3 (columns: Event, Trigger · emitter, Payload extras · `updated_from`, Vis, WH, NT · RL, Other, Keys; legend codes per catalogue 3.0). The base envelope (section 2) applies; the payload column lists the `payload` beyond the envelope as typed fields (`?` optional). Every row is internal (`visibility = internal`), has no webhook mapping and no rule trigger, is written in the business transaction as one `outbox` row with `sync_id` from `workspace_sync` (events.md 1.4), and never carries secrets. Rows marked `AU` also write the `audit_log` row (`action` = event type).

Totals: **25 new events** (sections A and A2; A2 added by interview patch P06/PCAT, v0.4). Domain 06 reconciled ~53 earlier draft names against the catalogue: the other 44 map to existing catalogue events (map in `data-model/06-...md` section 27.1) and are **not** repeated here.

## A. New events (9)

### A.1 Data and audit (`exporter`, `importer`, `platform`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `export_recipient.added` | admin adds an allowed recipient for scheduled exports (`export.scheduled.manage`); `exporter` | `recipient {id uuid, kind enum(email,domain,s3_bucket), value str (lower-case)}, added_by uuid` | I | — | — | AU | N · W · AL |
| `export_recipient.removed` | admin removes it; schedules whose destinations no longer match pause (`export_schedule.updated`); `exporter` | `recipient_id uuid, kind enum(email,domain,s3_bucket), value str, affected_schedule_ids uuid[]` | I | — | — | AU | N · W · AL |
| `import_mapping_preset.deleted` | delete a saved mapping preset (`import.create`); `importer` | `preset_id uuid, name str, source enum(linear,jira,github_issues,csv)` | I | — | — | — | N · W · `import_presets` |
| `audit_anchor.failed` | hourly anchor write to the S3 Object Lock bucket failed (`tick-audit-anchor`); `platform` | `workspace_id uuid, from_seq int, to_seq int, error_code str, attempts int, consecutive_failures int` | I | — | NT: system_notice (admins, after 3 consecutive failures) | alarm | T · W · OB (IK `audit_anchor.failed:{workspace_id}:{hour_epoch_s}`) |

### A.2 Plans and limits (`billing`, `platform`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `plan.expiring` | timer at T-14 d and T-3 d before `workspace_plans.valid_until` or `trial_ends_at` (SaaS trial, billing period, manual plan); on-prem uses `license.expiring`; `billing` | `plan_key str, valid_until ts, days_left int, source enum(trial,billing,manual)` | I | — | NT: system_notice (owners) | — | T · W · OB (IK `plan.expiring:{workspace_id}:{valid_until_epoch_s}:{days_left}`) |
| `rate_limit_override.set` | instance admin sets a multiplier, per-hour limits or endpoint limits for a workspace, user, OAuth app or API key (`instance.plan.assign`); `billing` | `override {id uuid, subject_kind enum(workspace,user,oauth_app,api_key), subject_id uuid?, multiplier num?, requests_per_hour int?, complexity_per_hour int?, endpoint_limits json?, expires_at ts?, reason str}` · changed fields | I | — | — | CI AU | V · W · AL |
| `rate_limit_override.removed` | removal or expiry sweep | `override_id uuid, subject_kind enum(workspace,user,oauth_app,api_key), subject_id uuid?, cause enum(removed,expired)` | I | — | — | CI AU | V · W · AL |

### A.3 AI providers (`platform`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `ai_provider.configured` | create, update, set default, enable/disable, delete a Bedrock or API-key provider, change token budget (`ai.provider.manage`); keys and role ARNs are never in the payload; `platform` | `provider {id uuid, kind enum(bedrock,api_key,local), vendor str?, name str, region str?, is_default bool, is_enabled bool, monthly_token_budget int?, hard_cap bool, budget_alert_pct int, deleted bool}` · changed fields | I | — | — | CI AU | V · W · AL |
| `ai_provider.tested` | "Test connection" button | `provider_id uuid, result enum(ok,failed), error_code str?` | I | — | — | — | N · W · AL |

## A2. Interview patch P06/PCAT (v0.4): vouchers, billing, retention, restricted webhooks, secrets (16 events)
Voucher, discount and instance events have `workspace_id` null where noted and are written to 06's `instance_audit_log` (17.3) plus, when they concern a workspace, to that workspace's `audit_log`. `seat.changed` payload is the contract of `addenda/01-events.md` (note 1); 06 registers it and consumes 01's member events.

### A2.1 Vouchers and billing (`billing`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `voucher.created` | instance admin creates a voucher (`instance.voucher.manage`); `billing` | `voucher {id uuid, code_hint str (last 4), kind enum(percent,amount,free_months), value num, currency str?, scope enum(plan,seats,workspace), plan_keys str[], program enum(education,nonprofit,startup,custom), max_redemptions int?, valid_from ts, valid_to ts?}, created_by uuid`; `workspace_id` null | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `voucher.updated` | edit, deactivate or reactivate; `billing` | `voucher_id uuid, active bool, valid_to ts?, max_redemptions int?` · changed fields; `workspace_id` null | I (instance audit) | — | — | AU SIEM | V · N · AL |
| `voucher.redeemed` | workspace Owner redeems a code (`billing.manage`); `billing` | `voucher_id uuid, code_hint str, redemption_id uuid, redeemed_by uuid, kind enum(percent,amount,free_months), value num, scope enum(plan,seats,workspace), expires_at ts?, redeemed_count int` | I | — | NT: system_notice (owners) | AU SIEM | N · W · AL (IK `voucher.redeemed:{voucher_id}:{workspace_id}`) |
| `voucher.expired` | job `voucher.expire`: voucher past `valid_to` or a redemption reached `expires_at`; `billing` | `voucher_id uuid, redemption_id uuid?, workspace_id uuid?, cause enum(voucher_valid_to,redemption_expired,exhausted)` | I | — | NT: system_notice (owners, when a redemption expires) | AU | T · W · OB (IK `voucher.expired:{voucher_id}:{redemption_id}`) |
| `workspace_discount.changed` | discount applied (voucher or manual), ended early, or expired; `billing` | `discount {id uuid, source enum(voucher,manual), kind enum(percent,amount,free_months), value num, scope enum(plan,seats,workspace), starts_at ts, ends_at ts?}, change enum(applied,ended,expired)` | I | — | — | AU SIEM | V · W · AL |
| `seat.changed` | 06 consumes `member.joined`, `member.suspended`, `member.unsuspended`, `member.removed`, member type/weight/policy change; one event per change; `billing` | `user_id uuid?, member_type enum(internal,customer,guest), delta_units num, seats_before num, seats_after num, billable_seats num, seat_policy enum(all_active_humans,internal_only,weighted), cause enum(joined,unsuspended,suspended,removed,expired,claimed,type_weight_changed,policy_changed)` | I | — | — | CI | V · W · OB (IK `seat:{workspace_id}:{member_id}:{member_version}`) |
| `billing.subscription_updated` | provider webhook or daily reconcile changes the mirrored subscription; `billing` | `subscription {id uuid, billing_provider str, status enum(incomplete,trialing,active,past_due,paused,canceled), plan_key str, interval enum(month,year), seats int, period_end ts, cancel_at_period_end bool}` · changed fields | I | — | NT: system_notice (owners, when `past_due` or `canceled`) | AU | V · W · AL |
| `billing.invoice_synced` | invoice mirrored or its status changed; `billing` | `invoice {id uuid, external_invoice_id str, status enum(draft,open,paid,void,uncollectible), total_cents int, currency str, period_start date, period_end date}` | I | — | NT: system_notice (owners, when `open`) | — | V · W · AL |
| `billing.payment_failed` | provider reports a failed payment; `billing` | `invoice_id uuid?, attempt int, next_retry_at ts?, plan_key str` | I | — | NT: system_notice (owners) | AU | T · W · OB (IK `billing.payment_failed:{invoice_id}:{attempt}`) |
| `billing.trueup_applied` | monthly job `billing.proration_trueup` created the provider invoice item; `billing` | `period_start date, period_end date, amount_cents int, currency str, seat_events int, external_ref str` | I | — | NT: system_notice (owners) | AU | T · W · OB (IK `trueup:{workspace_id}:{period_start}`) |

### A2.2 Retention (`platform`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `retention.cleanup_executed` | "delete not important" executed (`retention.cleanup`, job `retention.purge_not_important`); `platform` | `run_id uuid, targets str[] (notifications,files,email_messages), rows_by_target json, bytes_freed int, skipped_keep int, requested_by uuid` | I | — | NT: system_notice (requester) | AU SIEM | N · W · AL (IK `retention.cleanup:{run_id}`) |
| `retention.importance_changed` | an item set to `not_important` or `keep` by an admin or by bulk marking (per-user marking of own notifications is not audited); `platform` | `target enum(notifications,files,email_messages), count int, importance enum(normal,not_important,keep), filter json?, by uuid` | I | — | — | AU | N · W · AL |

### A2.3 Webhooks and secrets (`integrations`, `platform`)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `webhook.restricted_access_changed` | `include_restricted` opt-in toggled (needs `webhook.manage` and visibility of the levels); `integrations` | `webhook_id uuid, include_restricted bool, previous bool, security_level_ids uuid[], acknowledged_warning bool` | I | — | NT: system_notice (admins) | AU SIEM | V · W · AL |
| `webhook.restricted_suppressed` | hourly aggregate: events of restricted issues dropped for a webhook (no deliveries stored); `integrations` | `webhook_id uuid, suppressed_count int, window_start ts, window_end ts, enabler_lost_access bool` | I | — | — | AU | T · W · OB (IK `webhook.restricted_suppressed:{webhook_id}:{hour_epoch_s}`) |
| `secret.rotated` | managed certificate/key rotated (SAML SP signing or encryption, retired purged); `platform` | `secret_id uuid, owner_domain str, owner_ref str, purpose str, from_version int, to_version int, fingerprint_sha256 str (new), not_after ts` (no key material) | I | — | NT: system_notice (admins) | AU SIEM | N · W · AL |
| `secret.expiring` | daily job: certificate expires in 60, 30 or 7 days; `platform` | `secret_id uuid, owner_ref str, purpose str, not_after ts, days_left int` | I | — | NT: system_notice (owners and admins) | — | T · W · OB (IK `secret.expiring:{secret_id}:{days_left}`) |

### A2.4 Events owned elsewhere that 06 consumes or relays (not registered here)
`security_level.created|updated|archived`, `security_level.member_added|member_removed`, `issue.security_level_changed`, `security.override_used`, `security.access_denied_probe` (02, S1); `instance_admin.granted|revoked` and `member.*` (01); `email_message.importance_changed` (05). 06 relays them to `audit_log` / `audit_sinks` (level `security`) and applies S1 suppression rules on webhooks, notifications and Slack/Teams routes (`data-model/06-...md` 4.1, 7.2, 8.2).

## B. Existing events whose payload enums this domain uses (no change to the catalogue)
| Event | Use by 06 |
|---|---|
| `usage.limit_warning`, `usage.limit_reached`, `usage.limit_cleared` | `resource` values `rule_runs, seats, storage_bytes, translation_chars, api_requests, ai_tokens, exports, webhooks` (all in the catalogue enum); AI budget and translation caps use these events, no new ones |
| `job.started` `kind` | the catalogue enum is complete, except that v0.4 job `retention.purge_not_important` uses `retention_cleanup` (**add to the enum**); each value is mapped to a `jobs.kind` through `job_kinds.event_kind` (06 section 24.2) |
| `rule_run.skipped` `reason` | `depth, reentry, origin, disabled, limit_throttled, cascade_cycle` (06 `rule_runs.skip_reason`) |
| `integration.status_changed` `to` | `connected, degraded, error`; 06 `needs_reauth` maps to `error` with `error_code=reauth_required` |

## C. Mapping notes (recorded for the catalogue owners)
- `rule_run.completed` is emitted only for persisted runs (matched executions, `debug_until`, dry run); the catalogue wording "matched or not" would multiply outbox rows by rules x events (06 D-auto-17, S11): the catalogue wording is corrected accordingly.
- Catalogue 6 names `rules.next_fire_at`; the column is `rule_schedules.next_fire_at` (1:1 table, same semantics).
- `sync_log`, `usage_events`, `reminders`, `webhook_in_log` (= `incoming_webhook_receipts`), `integration_event_log` (= `integration_event_receipts`) stores referenced by the catalogue exist as tables of domain 06.
- Catalogue 5.1 `events-notifications` message group = `scope.issue_id`; 06 stores it as `jobs.group_key`/`outbox.ordering_key`.

## D. F-doc requests (Nov 17): catalogue deltas that no F addendum carries
Source: `data-model/06-...md` section "F-doc requests resolved". No new event type; one enum value and mapping notes.
| Catalogue item | Change | Reason |
|---|---|---|
| `job.started.job.kind` enum | add `release_announce` (job `planning.release_announce`, F11 R-F11-11); there is no `F11-events.md` addendum, so it is registered here | user-visible announce job with partial results in `jobs.result` |
| `job.started.job.kind` mapping | `analytics_rebuild` (F23 addendum) is carried by job `analytics.rebuild`; `translation_batch` by `translate.batch`; `workflow_rebind`, `field_recompute`, `field_index_build` (F06 addendum) by `workflow.rebind_run`, `fields.recompute`, `fields.index_build` | `job_kinds.event_kind` column (06 24.2) |
| `notification.dispatched.status`, `usage.limit_*` `resource`, `export_job.requested.kind` | already extended by `F17-events.md` (`skipped_read`, `rate_limited`, `skipped_not_linked`, `skipped_expired`), `F25-events.md` (`issues`, `teams`) and `F12-events.md` (`documents`); 06 tables accept the same values (8.3, 13.7, 11.5) | no duplicate rows here |
| `change_log.action` | `revoke` (F17-R4, tombstone for users who lost access) and entity type `view_user_state` (F08): both are storage values of 06 `change_log` (9.6), mentioned in `F17-events.md` and `F08-events.md` | consistency only |

## E. Owner-answer deltas (Nov 17, batches 6-8; no new event names)
| Event | Field | Added value | Why |
|---|---|---|---|
| `sync_connector.created` | `connector.system` | `salesforce`, `hubspot` | D-F14-5 native CRM connectors (entity scope `customers`); `direction` and `conflict_policy` unchanged |
| `webhook.auto_disabled` | `consecutive_failures` | range 3..20 | D-F19-7 threshold default 5, configurable 3-20 per webhook |
