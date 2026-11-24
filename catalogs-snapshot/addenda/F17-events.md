# Addendum F17: event changes from `features/F17-notifications-realtime.md`

One new event (`realtime_policy.updated`, Nov 18, F17 8.6a) plus enum extensions (same table format as `catalogs/events.md` 3.16).

| Event | Change |
|---|---|
| `notification.dispatched` | `status` enum gains `skipped_read` (read, archived or snoozed during the grace delay), `rate_limited` (per-user channel cap), `skipped_not_linked` (Slack/Teams account not linked or push has no active subscription), `skipped_expired` (quiet-hours deferral older than 24 h or read at wake). Mirrors the `notification_deliveries.status` check (request R3). |
| `notification.created` | `channels_planned` is computed after prefs, locks, quiet hours, digest and storm guard; payload `notification.payload.also str[]` lists notification types merged into the row (RULE-2). |
| `notification.deleted` | `reason` enum unchanged (`user`, `retracted`, `retention`); `retracted` is also produced on `issue.security_level_changed` for recipients who lose access. |
| `subscriber.removed` | consumed with `reason=inbox` (`Shift+S`) and `reason=access_lost` (S1). |
| `change_log.action` (not an event) | gains `revoke` (access lost; tombstone `access_revoked` in sync packets), request R4. |

## F17.2 New event (1), emitter `notify`
Same column format as `catalogs/addenda/F25-events.md`.
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `realtime_policy.updated` | a `realtime.*` setting is written at instance, workspace or team scope (also by kill switch or floor change); `notify` | `scope_type enum(instance,workspace,team), scope_id uuid?, mode enum(poll,hybrid,push), poll_interval_s int, push_channels str[], policy_version int, changed_keys str[]`; `workspace_id` null for instance scope | I | — | — | AU | T · N · OB (IK `realtime_policy.updated:{scope_id}:{policy_version}`) |

Permissions: no new atoms; writes use `workspace.settings.edit`, the team settings atoms (`team.settings.collaboration.edit`) and `instance.settings.manage`.

Bookkeeping events stay out of rules and webhooks (catalogue 1.6).

## F17.3 New events (6), strict data rules (Nov 20, D-BDB-8), emitter `strictdata` / `storagekey` (packages of F17 8.9a)
Same column format as F17.2. No event carries a key, a salt or a data key (invariant K1); payloads hold ids, counts and enums only. Bookkeeping: a plain re-issue of a key to a known device emits nothing (metric `bdb_unlock_total`).
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `strict_data_rules.enabled` | an admin switched `security.strict_data_rules` on (`PUT /v1/workspace/strict-data-rules`); `strictdata` | `policy_version int, local_storage enum(encrypted,memory), key_rotate_days int, entitlement_source enum(plan,addon,license_override), actor_user_id uuid` | I | — | NT: system_notice (workspace owners and admins) | CI AU SIEM | T · W · OB (IK `strict_data_rules.enabled:{workspace_id}:{policy_version}`) |
| `strict_data_rules.disabled` | an admin switched it off, or the workspace was deleted or banned and the policy was torn down; `strictdata` | `policy_version int, keys_shredded int, devices int, reason enum(admin,workspace_deleted), actor_user_id uuid?` | I | — | NT: system_notice (workspace owners and admins) | CI AU SIEM | T · W · OB (IK `strict_data_rules.disabled:{workspace_id}:{policy_version}`) |
| `browser_store_key.registered` | first key issued to a browser profile (new `browser_store_keys` row, epoch 1); `storagekey` | `user_id uuid, device_id uuid, label str?, key_epoch int, policy_version int` | I | — | — | AU | N · U · AL |
| `browser_store_key.rotated` | a device key epoch changed: graceful (age or data key generation) or shred (user or admin); `storagekey` | `scope enum(device,user,workspace), kind enum(graceful,shred), reason enum(scheduled,generation,user,admin), keys int, user_id uuid?, device_id uuid?, actor_user_id uuid?` | I | — | — | AU SIEM (shred) | N · W · AL |
| `browser_store_key.revoked` | keys revoked and salts zeroed: sign-out, device removed, session revoked, member removed, ban, cap eviction, idle expiry, policy disabled, workspace deleted; `storagekey` | `reason enum(sign_out,device_removed,session_revoked,member_removed,banned,user_rotated,admin_rotated,policy_disabled,workspace_deleted,cap_evicted,idle_expired), keys int, user_id uuid?, device_id uuid?` | I | — | — | AU | N · U · AL |
| `browser_store_key.denied` | an unlock was refused (rate limited, policy off, device revoked, memory-only, not a member); sampled one per minute per user; `storagekey` | `reason enum(rate_limited,policy_off,revoked,memory_only,not_a_member), device_id uuid?, count_suppressed int` | I | — | — | SIEM | N · U · AL |

## Amendments to existing events (strict data rules)
| Event | Field | Added value | Why |
|---|---|---|---|
| `setting.updated.key` | `key` | `security.strict_data_rules`, `security.strict_local_storage`, `security.strict_key_rotate_days`, `sync.at_rest_encryption`, `sync.evict_closed_days`, `sync.cache_comments`, `sync.pii_mode` | registry rows added in `data-model/03` 3.29.1 |
| `auth.session_revoked` | consumers | consumed by `storagekey` (revokes the device keys bound to `session_id`; `all=true` revokes every key of the user) | F17 8.9a revocation signals |

