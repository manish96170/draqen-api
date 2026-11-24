# Addendum 05 (service desk): events missing from `catalogs/events.md`

Source: `data-model/05-service-desk.md` (reconciliation R12). Table format, legends and snapshot types are those of `catalogs/events.md` section 3.0: columns **Event** | **Trigger · emitter** | **Payload extras · `updated_from`** | **Vis** | **WH** | **NT · RL** | **Other** | **Keys** (`IK · OS · Store`). Emitter modules: `desk` (customers, email, CSAT, canned, macros, intake), `sla` (calendars, policies, timers).

Totals: **25 new events** (section A: 8 customer, 3 SLA, 6 canned/CSAT, 8 email/participants; v0.4 adds `email_message.importance_changed`), **6 payload amendments** to existing catalogue rows (section B), and a **name map** (section C) that accounts for every event-like name of the first draft of `05-service-desk.md` (including the names found unregistered): most map to existing catalogue events, the rest are the 24 new rows.

## A. New events

### A.1 Customer (extends 3.13, module `desk`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `customer.merge_finalized` | job `customer.merge_finalize` after `undo_until` passed; merge items purged, source archived | `merge_id, source_customer_id, target_customer_id, finalized_at ts` | I | — | — | RT AU | N · C · AL |
| `customer_tier.created` | tier editor | `tier {id, key, name, color?, sla_policy_id?, sla_calendar_id?, is_default bool}` | I | — | — | CI AU | V · W · AL |
| `customer_tier.updated` | edit name, colour, order, default, pinned policy or calendar | `tier …` · `updated_from` | I | — | — | CI AU | V · W · AL |
| `customer_tier.archived` | archive (customers moved first) | `tier_id, moved_customer_count int` | I | — | — | CI AU | V · W · AL |
| `customer_health_config.updated` | health weights, window, bands, enable switch | `config {is_enabled bool, window_days int, weights json, bands json, recompute_cron}` · `updated_from` | I | — | — | CI AU | V · W · AL |
| `customer_domain.added` | add a sender domain to a customer | `domain {id, customer_id, domain, create_contacts_from_email bool}` | I | — | — | CI AU | V · C · AL |
| `customer_domain.removed` | remove | `domain_id, customer_id, domain` | I | — | — | CI AU | V · C · AL |
| `customer_domain.verified` | DNS TXT proof or staff attestation | `domain_id, customer_id, domain, method enum(dns,attestation), verified_by?` | I | — | — | CI AU | V · C · AL |

### A.2 SLA (extends 3.14, module `sla`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `sla_calendar.assigned` | calendar assigned to or removed from a team (`sla_calendar_assignments`) | `calendar_id?, team_id?, previous_calendar_id?` | I | — | — | CI AU | V · W · AL |
| `sla_applicability.updated` | applicability rule list edit (add, reorder, enable, change policy) | `team_id?, rules [{id, name, policy_id, is_enabled, position}]` · `updated_from` | I | — | — | CI AU | V · W · AL |
| `sla_pause_rule.updated` | workflow editor toggle of "pauses SLA" on a status, or a workspace-scope rule edited; job `sla.reevaluate_pause` follows | `rule {id, scope enum(workspace,policy_version), kind enum(status,filter), status_id?, applies_to enum(all,first_response,resolution,triage), reason_key, is_enabled bool, source enum(workflow_editor,blueprint,policy)}`, `affected_open_count int` · `updated_from` | I | — | — | CI AU | V · W · AL |

### A.3 Canned responses, CSAT templates (extends 3.15, module `desk`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `canned_category.created` | category editor | `category {id, name json, team_id?}` | I | — | — | — | V · W · AL |
| `canned_category.updated` | rename, reorder | `category …` · `updated_from` | I | — | — | — | V · W · AL |
| `canned_category.deleted` | archive (responses keep working, uncategorised) | `category_id` | I | — | — | — | V · W · AL |
| `csat_template.created` | CSAT admin | `template {id, name, team_id?, is_default bool, scale_max int, deliver_email bool, deliver_in_ticket bool, expires_after_days int}` | I | — | — | AU | V · W · AL |
| `csat_template.updated` | edit question, delivery, expiry, comment rules | `template …` · `updated_from` | I | — | — | AU | V · W · AL |
| `csat_template.archived` | archive | `template_id` | I | — | — | AU | V · W · AL |

### A.4 Email channel and participants (extends 3.15, module `desk`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `email_domain.created` | custom sender domain added (DNS records shown) | `domain {id, domain, integration_id?, status enum(pending)}` | I | — | — | AU | V · W · AL |
| `email_domain.removed` | domain removed | `domain_id, domain` | I | — | — | AU | V · W · AL |
| `email_message.quarantined` | sender policy `quarantine` or spam verdict holds the message for review | `message_id, address_id, from, reason enum(unknown_sender,sender_policy,spam_suspect)` | I | — | NT: system_notice (support lead, digest) | AN | X · N · `email_messages` |
| `email_message.released` | agent releases a quarantined message (creates ticket or comment) or rejects it | `message_id, action enum(release,reject), issue_id?, released_by` | I | — | — | AN AU | N · N · `email_messages` |
| `email_message.delivered` | provider delivery confirmation | `message_id, recipient, delivered_at ts` | I | — | — | AN | X · N · `email_messages` |
| `email_message.importance_changed` | agent or admin marks a message `normal`, `not_important` or `keep` (single or bulk; the purge itself emits 06's `retention.cleanup_executed`) | `message_id, importance enum(normal,not_important,keep), previous_importance, marked_by, bulk_count int?` | I | — | — | AN AU | V · N · `email_messages` |
| `issue_participant.added` | requester or CC added from an inbound message or by an agent | `issue_id, email, name?, role enum(requester,cc), contact_id?, added_from_message_id?` | I | — | — | RT | A · I · IE |
| `issue_participant.removed` | agent removes a CC, or recipient mutes replies (`is_muted`) | `issue_id, email, reason enum(removed,muted)` | I | — | — | RT | A · I · IE |

Interview patch P05/PCAT (v0.4): `retention.cleanup_executed`, `seat.changed`, `security_level.*`, `issue.security_level_changed`, `security.override_used` are owned by 06 and 02 and are not re-registered here; 05 only consumes them. The `intake.manage` guard is in `addenda/05-permissions.md`. `intake_source.*`, `email_address.*`, `email_suppression.*` already exist in 3.15.

## B. Payload amendments to existing rows

| Existing event | Amendment |
|---|---|
| `issue_sla.set` | `cause enum(created,priority,type,team,customer,tier,calendar,policy,rebase,reset,override_reset)` added to the payload (replaces the draft events `sla.started`, `sla.rebased`, `sla.reset`); also carries `policy_version int, target_s int, epoch int`. |
| `issue_sla.overridden` | `action enum(extend,reduce,stop,reset,resume_stopped)` (catalogue lists extend, stop, reset); `delta_s` replaces `extend_s`; `before`/`after` snapshots `{state, due_at, target_s, extension_s, paused_total_s, breached_at}`. |
| `issue_sla.met`, `issue_sla.breached` | add `priority int, policy_id uuid, target_s int, paused_s int` so 04's `sla_stats` consumer needs no join; the envelope `scope` carries `team_id` and `customer_id` (the issue's `reporter_customer_id`). 04's `issue_sla.started` is read as `issue_sla.set`. |
| `csat_survey.skipped` | `reason` extended with `no_recipient, suppressed_address, excluded_label`; catalogue value `recent` is the minimum-interval rule. |
| `email_message.*` (all rows) | Events for issues with `security_level_id` are internal, suppressed for webhooks unless the webhook opted in with `include_restricted` (S1 section 3). |
| `email_suppression.added` | `reason` enum is `bounce_hard, bounce_soft_repeated, complaint, manual, unsubscribe` (catalogue: bounce, complaint, manual); `expires_at?` added (soft bounces expire after 7 days). |
| `customer.health_changed` | `band` values are `good, watch, at_risk` (as catalogue); column `customers.health_band` uses the same values. `customer.visibility_changed` keeps the catalogue enum `assignee_display enum(names,team,hidden)` (03's setting spells `team_name`, mapped in the service). |

## C. Name map (draft name -> catalogue name)

| Draft name in `05-service-desk.md` | Now |
|---|---|
| `customer.created`, `customer.updated`, `customer.deleted`, `customer.merged`, `customer.health_changed`, `customer.visibility_changed` | same (existing) |
| `customer.archived`, `customer.restored` | `customer.updated` with `archived_at` in `changed[]` |
| `customer.merge_undone` | `customer.merge_reverted` (existing) |
| `customer.merge_finalized` | new (A.1) |
| `customer_tier.created|updated|archived` | new (A.1) |
| `customer_health_config.updated` | new (A.1) |
| `customer_domain.added|removed|verified` | new (A.1); `customer_domain.updated` dropped (edit of the flag is `removed` + `added`) |
| `customer_contact.added|updated|removed|linked_user` | `customer.contact_added|contact_updated|contact_removed`; `linked_user` is `customer.contact_updated` |
| `customer_request.created|updated|deleted|linked|unlinked` | same (existing) |
| `customer_note.created|updated|deleted` | `customer.note_added|note_updated|note_deleted` |
| `issue_share.created|updated|revoked|expired` | not emitted by 05 (01 owns `issue_shares`, R1) |
| `calendar.created|updated|archived` | `sla_calendar.created|updated|deleted` |
| `calendar.assigned` | `sla_calendar.assigned` (new, A.2) |
| (holidays inside `calendar.updated`) | `sla_holiday.added|removed` (existing) |
| `sla_policy.created|updated|archived` | same (existing) |
| `sla_policy.version_published` | `sla_policy.updated` (+ `sla_policy.recalculation_requested`, existing) |
| `sla_applicability.updated` | new (A.2) |
| `sla.started`, `sla.rebased`, `sla.reset`, `sla.extended` | `issue_sla.set` / `issue_sla.due_changed` (existing, B) |
| `sla.paused`, `sla.resumed` | `issue_sla.paused`, `issue_sla.resumed` |
| `sla.warned` | `issue_sla.at_risk` |
| `sla.escalated` | `issue_sla.escalation_triggered` |
| `sla.breached`, `sla.met`, `sla.stopped` | `issue_sla.breached`, `issue_sla.met`, `issue_sla.stopped` |
| `sla.overridden` | `issue_sla.overridden` |
| (pause toggle) | `sla_pause_rule.updated` (new, A.2) |
| `canned_category.created|updated|archived` | `canned_category.created|updated|deleted` (new, A.3) |
| `canned_response.created|updated|used` | same (existing); `canned_response.archived` -> `canned_response.deleted` |
| `macro.created|updated` | same (existing); `macro.archived` -> `macro.deleted`; `macro.run` -> `macro.executed` |
| `csat_template.created|updated|archived` | new (A.3) |
| `csat.survey_scheduled|survey_sent|survey_expired|survey_skipped` | `csat_survey.scheduled|sent|expired|skipped` |
| `csat.response_received` | `csat_response.submitted` |
| `email_domain.created|removed` | new (A.4) |
| `email_domain.verified|failed` | `email_domain.verification_changed` (existing) |
| `intake_source.created|updated` | same (existing); `intake_source.disabled` -> `intake_source.updated`; archive -> `intake_source.deleted` |
| `email_address.created|updated` | same (existing); `email_address.verified|errored|disabled` -> `email_address.updated`; removal -> `email_address.deleted` |
| `email.received` | `email_message.received` |
| `email.matched`, `email.ticket_created` | `email_message.matched` (`match_by=new_ticket` for the latter) |
| `email.dropped` | `email_message.rejected` |
| `email.quarantined`, `email.released`, `email.delivered` | `email_message.quarantined|released|delivered` (new, A.4) |
| `email.importance` (new in v0.4) | `email_message.importance_changed` |
| `email.queued|sent|bounced|complained|failed` | `email_message.queued|sent|bounced|complained|failed` |
| `email_suppression.added|released` | `email_suppression.added|removed` |
| `issue_participant.added|removed` | new (A.4) |

## D. F-doc request pass (Nov 17, `05-service-desk.md` section "F-doc requests resolved")

Every other event the accepted F10/F14/F15/F16/F17/F20/F23 requests rely on is already in the catalogue or in addenda F14, F15 and F16 (`customer.project_linked|unlinked`, `customer_fx_rates.updated`, `customer_demand.recomputed`, `email_template.created|updated|reset`, `queue.round_robin_assigned`, `issue_sla.stopped` reasons). One event is genuinely missing: the merge state `failed` (F14 R-F14-3) had no event.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `customer.merge_failed` | job `customer.merge` or `customer.merge_finalize` ends with `customer_merges.state='failed'` after retries | `merge_id, source_customer_id, target_customer_id, phase enum(merge,undo,finalize), error_code str, progress {entity_type: {total int, done int}}` | I | — | NT: `system_notice` (performer and customer owner) | RT AU | N · C · AL (`customer_merge:{merge_id}:failed`) |

Totals after this pass: **26 new events** (+1), 0 new permission atoms (see the end of `05-permissions.md`).

## Owner-answer deltas (Nov 17, batches 6-8; no new event names)
| Event | Field | Added value | Why |
|---|---|---|---|
| `customer.updated` | `changed[]` | `no_external_translation`, `crm_locked_fields` | D-F24-5 per-customer translation switch; D-F14-5 CRM-owned field list |
| `translation.failed` | `error_code` | `blocked_customer` | refused because the issue's customer has `no_external_translation=true` |
