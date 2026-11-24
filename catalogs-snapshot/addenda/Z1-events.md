# Addendum Z1: events added by the owner-answer patch pass (Nov 17)

Cross-domain items from `features/DECISIONS-ANSWERED.md` (batches 2, 3, 4): licence/trial/ban lifecycle (06 28), trial-abuse matching, automation detection, cross-company grants (01 P1), superadmin recovery (01 P3). Same table format as `06-events.md`. All internal visibility, no webhook, one outbox row in the business transaction, never carry secrets, hashes or raw identifiers. Instance-level events have `workspace_id` null in the envelope; ban events for a workspace carry its id.

## Z1.1 Lifecycle and ban events (6), emitter `licensing`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `account.trial_started` | workspace created (hosted) or first boot of an installation starts the 30-day Enterprise trial; `licensing` | `scope enum(workspace,deployment), trial_started_at ts, trial_ends_at ts, plan_key str, deployment_licence_id uuid?` | I | — | NT: system_notice (workspace owners; instance admins when scope is deployment) | AU | T · W · OB (IK `account.trial_started:{workspace_id or deployment}:{trial_started_at_epoch_s}`) |
| `account.grace_started` | trial lapsed without licence or payment, 30-day grace begins (job `licence.lifecycle_tick`); `licensing` | `scope enum(workspace,deployment), grace_started_at ts, grace_ends_at ts, will_ban bool` | I | — | NT: system_notice (owners and instance admins, daily reminder until payment) | AU | T · W · OB (IK `account.grace_started:{workspace_id or deployment}:{grace_started_at_epoch_s}`) |
| `account.banned` | grace ended (enforced deployments only) or superadmin ban (`instance.account.ban`); `licensing` | `scope enum(workspace,deployment), reason_code enum(trial_expired,grace_expired,payment_failed,abuse,manual), banned_at ts, actor_user_id uuid?, source enum(system,instance_admin), note_present bool` | I | — | NT: system_notice (owners, instance admins) | AU SIEM | T · W · AL (IK `account.banned:{workspace_id or deployment}:{banned_at_epoch_s}`) |
| `account.unbanned` | superadmin re-enables the account or payment/licence confirmed (`instance.account.unban`); `licensing` | `to_state enum(active,grace), reason_code enum(paid,licence_installed,manual,error_correction), actor_user_id uuid?, source enum(system,instance_admin,billing_hook), superseded_exception_count int` | I | — | NT: system_notice (owners) | AU SIEM | N · W · AL |
| `account.readonly_granted` | superadmin grants a read-only exception for a banned scope (`instance.account.readonly.manage`); `licensing` | `exception_id uuid, scope_type enum(workspace,team,project), scope_id uuid, expires_at ts?, allow_export bool, actor_user_id uuid` | I | — | NT: system_notice (owners) | AU SIEM | N · W · AL |
| `account.readonly_revoked` | exception revoked by superadmin, expired (hourly job) or superseded by `account.unbanned`; `licensing` | `exception_id uuid, scope_type enum(workspace,team,project), scope_id uuid, reason enum(revoked,expired,superseded), actor_user_id uuid?` | I | — | NT: system_notice (owners) | AU SIEM | N · W · AL |

## Z1.2 Trial-abuse and automation events (4), emitter `licensing`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `trial_abuse.flagged` | a new trial scores at or above `abuse.match.threshold_flag` against an expired, banned or abusive account (job `trial_abuse.scan`); never bans; `licensing` | `signal_id uuid, new_workspace_id uuid, matched_workspace_id uuid, score num, needs_review bool, matched_kinds str[]` (kind names only, no hashes) | I (instance audit) | — | NT: system_notice (instance admins; immediate when `needs_review`) | AU | T · N · OB (IK `trial_abuse.flagged:{new_workspace_id}:{matched_workspace_id}`) |
| `trial_abuse.reviewed` | superadmin dismisses or confirms a flag (`instance.abuse.review`); `licensing` | `signal_id uuid, decision enum(dismissed,confirmed), reviewer_user_id uuid, note_present bool` | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `automation.detected` | automation signals recorded for a request (first row per dedupe bucket, mostly on banned scopes); `licensing` | `detection_id uuid, workspace_id uuid?, scope_type str?, scope_id uuid?, score int, signal_keys str[], was_banned_scope bool, actor_type str, action_taken enum(logged,blocked,blocked_notified,rate_limited)` | I (instance audit) | — | NT: system_notice (instance admins, deduped per fingerprint per 10 min, only when `was_banned_scope`) | AU SIEM | T · N · OB (IK `automation.detected:{dedupe_key}`) |
| `automation.blocked` | request blocked because score reached `automation.block_threshold` or the fingerprint is already flagged; `licensing` | `detection_id uuid, workspace_id uuid?, route str, score int, reason enum(threshold,flagged_fingerprint,banned_scope)` | I (instance audit) | — | — | AU | T · N · OB (IK `automation.blocked:{detection_id}:{minute_epoch_s}`) |

## Z1.3 Cross-company grants (4), emitter `identity` (see `features/F02` 4.4 and `data-model/01` P1)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `organization_grant.created` | grantor organisation shares an issue, team or project with another organisation (`org.grant.manage`); `identity` | `grant_id uuid, grantor_org_id uuid, grantee_org_id uuid, scope_type enum(issue,team,project), scope_id uuid, level enum(view,comment), expires_at ts, actor_id uuid` | I | — | NT: system_notice (admins of the grantee organisation) | AU SIEM | V · W · AL |
| `organization_grant.updated` | level or expiry changed; `identity` | `grant_id uuid, grantor_org_id uuid, grantee_org_id uuid, scope_type str, scope_id uuid, level str, expires_at ts, actor_id uuid`; `updated_from {level?, expires_at?}` | I | — | — | AU SIEM | V · W · AL |
| `organization_grant.revoked` | grant revoked by an admin or by a hook (team moved, organisation or scope deleted); `identity` | `grant_id uuid, grantor_org_id uuid, grantee_org_id uuid, scope_type str, scope_id uuid, reason enum(revoked,scope_moved,scope_deleted,organization_deleted), actor_id uuid?` | I | — | NT: system_notice (admins of the grantee organisation) | AU SIEM | N · W · AL |
| `organization_grant.expired` | grant reached `expires_at` (job `identity.expire_org_grants`, also warns 7 days before); `identity` | `grant_id uuid, grantor_org_id uuid, grantee_org_id uuid, scope_type str, scope_id uuid, warning bool` | I | — | NT: system_notice (granting admin) | AU | T · W · OB (IK `organization_grant.expired:{grant_id}:{warning}`) |

## Z1.4 Superadmin bootstrap and recovery (2), emitter `identity`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `instance_admin.recovery_link_issued` | break-glass link created from the CLI while `auth.break_glass_enabled` is true; `identity` | `user_id uuid, expires_at ts, reason str, os_user str?` (`workspace_id` null; no token) | I (instance audit) | — | NT: system_notice (all other instance admins) | AU SIEM | N · N · AL |
| `instance_admin.credential_rotated` | bootstrap superadmin replaces the deploy-time password and enrols MFA (forced first login); `identity` | `user_id uuid, mfa_enrolled bool, is_bootstrap bool` (`workspace_id` null) | I (instance audit) | — | NT: system_notice (all instance admins) | AU SIEM | N · N · AL |
(`auth.break_glass_used` exists in `F01-events.md`, `instance_admin.granted|revoked` in `01-events.md`.)

## Z1.5 Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `plan.changed` | source | `trial` | trial start and trial-end fall back use the same source (also asked by F25); no change if already merged |
| `job.started` | job.kind | `licence_lifecycle` | user-visible console job result for the lifecycle tick (06 28.9), mapped to job `licence.lifecycle_tick` through `job_kinds.event_kind` |
