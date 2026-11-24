# Addendum Z6: events added for the multi-company deployment (Nov 20, ADR-013)

Source: `multi-company-deployment.md`, `features/F25` section 16, `features/F00` section 16, `data-model/06` section 30. Same table format as `Z1-events.md`. Instance-level events have `workspace_id` null in the envelope (payload carries the company id); company events carry it. All are internal visibility, no webhook, one outbox row in the business transaction, never carry DSNs, secret references, keys or personal data (user ids only). Emitter `tenancy` is a new module name owned by F25/F00 (`internal/tenancy`).

## Z6.1 Company lifecycle and placement (8), emitter `tenancy`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `tenant.provisioned` | provisioning job finished all steps and the placement is `active`; `tenancy` | `workspace_id uuid, slug str, tier enum(pooled,schema,silo), region str, ring str, database_ref str, blueprint_key str, plan_key str, actor_user_id uuid?` | I | — | NT: system_notice (owner) | AU | T · W · AL (IK `tenant.provisioned:{workspace_id}`) |
| `tenant.placement_changed` | placement row replaced through `control.set_placement` (move cut-over, ring or lane change excluded); `tenancy` | `workspace_id uuid, from_tier str, to_tier str, from_database_ref str, to_database_ref str, epoch int, move_id uuid?` | I | — | — | AU SIEM | V · W · AL (IK `tenant.placement_changed:{workspace_id}:{epoch}`) |
| `tenant.status_changed` | placement status changes (`read_only`, `suspended`, `moving`, `exporting`, `pending_deletion`, `failed`, `active`); `tenancy` | `workspace_id uuid, from_status str, to_status str, reason str?, actor_user_id uuid?` | I | — | NT: system_notice (owners, only for `read_only`, `suspended`, `pending_deletion`) | AU | V · W · AL (IK `tenant.status_changed:{workspace_id}:{epoch}:{to_status}:{changed_at_epoch_s}`) |
| `tenant.ring_changed` | operator changes the deploy ring or lane; `tenancy` | `workspace_id uuid, from_ring str, to_ring str, from_lane str?, to_lane str?, actor_user_id uuid` | I | — | — | AU | V · W · AL |
| `tenant.limits_changed` | per-company limits edited; `tenancy` | `workspace_id uuid, changed_keys str[], actor_user_id uuid` (values only in instance audit) | I | — | — | AU | V · W · AL |
| `tenant.kill_switch_set` | a kill switch turned on or off; `tenancy` | `workspace_id uuid, switch enum(api_writes,webhooks_out,email_out,rules,imports,exports,ai,push_realtime), enabled bool, reason_present bool, actor_user_id uuid` | I | — | NT: system_notice (owners) | AU SIEM | V · W · AL |
| `tenant.key_shredded` | company data key shredded (crypto-shred end of deletion, or key compromise response); `tenancy` | `workspace_id uuid, key_generation int, cause enum(deletion,incident,rotation_cleanup), kms_mode enum(shared_kek,company_cmk)` | I | — | — | AU SIEM | T · W · AL (IK `tenant.key_shredded:{workspace_id}:{key_generation}`) |
| `tenant.purged` | company data deleted from its placement (rows, schema or database) and tombstone written; `tenancy` | `workspace_id uuid, tier str, database_ref str, final_snapshot_retained bool, tombstone_until ts` (`workspace.deleted` is emitted by `identity`) | I | — | — | AU SIEM | T · W · AL (IK `tenant.purged:{workspace_id}`) |

## Z6.2 Moves and restore (6), emitter `tenancy`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `tenant.move_started` | move approved and copy begins; `tenancy` | `move_id uuid, workspace_id uuid, from_tier str, to_tier str, to_database_ref str, method enum(logical_replication,copy_readonly), requested_by uuid, approved_by uuid?` | I | — | — | AU SIEM | T · W · AL (IK `tenant.move_started:{move_id}`) |
| `tenant.move_cutover` | cut-over done (placement epoch bumped); `tenancy` | `move_id uuid, workspace_id uuid, epoch int, write_pause_ms int, rollback_until ts` | I | — | NT: system_notice (owners, banner removed) | AU SIEM | T · W · AL (IK `tenant.move_cutover:{move_id}`) |
| `tenant.move_completed` | soak finished and source cleaned; `tenancy` | `move_id uuid, workspace_id uuid, verify_ok bool, rows_moved int?` | I | — | — | AU | T · W · AL (IK `tenant.move_completed:{move_id}`) |
| `tenant.move_failed` | move failed or was aborted before cut-over; `tenancy` | `move_id uuid, workspace_id uuid, failed_step str, aborted bool` | I | — | NT: system_notice (instance admins) | AU SIEM | T · W · AL (IK `tenant.move_failed:{move_id}:{failed_step}`) |
| `tenant.move_rolled_back` | rollback after cut-over during soak; `tenancy` | `move_id uuid, workspace_id uuid, epoch int, actor_user_id uuid` | I | — | NT: system_notice (owners, instance admins) | AU SIEM | T · W · AL (IK `tenant.move_rolled_back:{move_id}`) |
| `tenant.restored` | company restore finished (mode rows, copy or swap); `tenancy` | `workspace_id uuid, mode enum(rows,company_copy,swap), restore_point ts, new_workspace_id uuid?, tables_restored int?, actor_user_id uuid` | I | — | NT: system_notice (owners) | AU SIEM | T · W · AL (IK `tenant.restored:{workspace_id}:{restore_point_epoch_s}:{mode}`) |

## Z6.3 Fleet migrations (3), emitter `tenancy`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `fleet.migration_run_started` | a fleet run starts (`workspace_id` null); `tenancy` | `run_id uuid, mode enum(expand,contract), code_version str, placements int, parallelism int` | I (instance audit) | — | — | AU | T · N · AL (IK `fleet.migration_run_started:{run_id}`) |
| `fleet.migration_run_finished` | run done, halted or failed (`workspace_id` null); `tenancy` | `run_id uuid, state enum(done,halted,failed,cancelled), items_done int, items_failed int, duration_s int` | I (instance audit) | — | NT: system_notice (instance admins when failed or halted) | AU | T · N · AL (IK `fleet.migration_run_finished:{run_id}`) |
| `fleet.migration_item_failed` | one placement item failed (`workspace_id` null); `tenancy` | `run_id uuid, database_ref str, schema_name str?, module str, migration str, sqlstate str?` | I (instance audit) | — | NT: system_notice (instance admins) | AU SIEM | T · N · AL (IK `fleet.migration_item_failed:{run_id}:{database_ref}:{module}:{migration}`) |

## Z6.4 Support access (6), emitter `tenancy`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `support_access.requested` | an operator requests a grant, or an admin creates one; `tenancy` | `grant_id uuid, workspace_id uuid, access_level enum(diagnostics,read,write), scope_type enum(workspace,team), expires_at ts, requested_by_kind enum(operator,company_admin,superadmin), ticket_ref_present bool` | I | — | NT: system_notice (owners and holders of `workspace.support_access.manage`) | AU SIEM | T · W · AL (IK `support_access.requested:{grant_id}`) |
| `support_access.approved` | company Owner or Admin gives consent, or an emergency grant is co-signed; `tenancy` | `grant_id uuid, workspace_id uuid, consent_state enum(approved,emergency), approver_user_id uuid, expires_at ts` | I | — | NT: system_notice (owners; all owners immediately when emergency) | AU SIEM | T · W · AL (IK `support_access.approved:{grant_id}`) |
| `support_access.denied` | company denies the request; `tenancy` | `grant_id uuid, workspace_id uuid, decided_by uuid` | I | — | NT: system_notice (requesting operator) | AU | T · W · AL (IK `support_access.denied:{grant_id}`) |
| `support_access.used` | first use of the grant, then at most one row per 5 minutes and every write; `tenancy` | `grant_id uuid, workspace_id uuid, grantee_user_id uuid, access_level str, request_count int, wrote bool` | I | — | — | AU SIEM | T · W · AL (IK `support_access.used:{grant_id}:{window_epoch_5m}`) |
| `support_access.revoked` | revoked by company admin, operator or superadmin; `tenancy` | `grant_id uuid, workspace_id uuid, revoked_by uuid, by_kind enum(company_admin,operator,superadmin)` | I | — | NT: system_notice (owners, grantee) | AU SIEM | T · W · AL (IK `support_access.revoked:{grant_id}`) |
| `support_access.expired` | job `support_access.expire` closes an expired grant; `tenancy` | `grant_id uuid, workspace_id uuid, use_count int` | I | — | NT: system_notice (owners) | AU | T · W · AL (IK `support_access.expired:{grant_id}`) |

## Z6.5 Operators (1), emitter `identity`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `instance_operator.scope_changed` | superadmin creates, edits or revokes an operator's atoms or scope (`workspace_id` null); `identity` | `user_id uuid, scope_kind enum(all,rings,workspaces,databases), atoms_added str[], atoms_removed str[], expires_at ts?, actor_user_id uuid` | I (instance audit) | — | NT: system_notice (all instance admins) | AU SIEM | V · N · AL |

## Z6.6 Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `workspace.suspended` | `reason` enum | none; the placement state is carried by `tenant.status_changed` | keeps one meaning per event |
| `plan.changed` | none | entitlement keys `tenancy.schema`, `tenancy.silo`, `tenancy.region_choice`, `tenancy.dedicated_kms` appear in `entitlement.changed` payloads | new keys only |

## Z6.7 Events consumed (no new rows)
`realm.created|updated|deleted`, `member.joined|suspended|unsuspended|removed` (01, feed `control.tenant_realm_index` and `tenant_member_index`), `workspace.created|suspended|deleted`, `user.profile_updated|disabled` (projection fan-out), `seat.changed`, `usage.limit_*` (06).
