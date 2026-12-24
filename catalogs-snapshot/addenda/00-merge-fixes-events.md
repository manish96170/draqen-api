# Merge fixes: events (findings of `catalogs/tools/merge.py`, decided with `data-model/99-reconciliation.md`)

Read last by the merge; authoritative for every event it mentions. Holds only decisions taken while merging; new events belong in the feature's own `F<NN>-events.md`.

## A. Field overrides (emitter module and visibility the source rows left out)

Emitter modules are the Go packages of `data-model/00-conventions.md` section 1 and `events.md` 3.0. Visibility `I` = internal only.

| Event | Emitter | Visibility |
|---|---|---|
| `user_prefs.updated` | `platform` | |
| `ai_suggestion.created` | `platform` | |
| `ai_suggestion.accepted` | `platform` | |
| `ai_suggestion.dismissed` | `platform` | |
| `loop_run.started` | `platform` | |
| `loop_run.completed` | `platform` | |
| `loop_run.failed` | `platform` | |
| `user.disabled` | `identity` | |
| `auth_identity.linked` | `identity` | |
| `auth_identity.unlinked` | `identity` | |
| `domain_join_rule.created` | `identity` | |
| `domain_join_rule.updated` | `identity` | |
| `domain_join_rule.deleted` | `identity` | |
| `organization.created` | `identity` | |
| `organization.linked` | `identity` | |
| `organization.unlinked` | `identity` | |
| `instance_admin.granted` | `identity` | |
| `instance_admin.revoked` | `identity` | |
| `customer_fx_rates.updated` | `desk` | |
| `customer_demand.recomputed` | `desk` | |
| `queue_config.updated` | `desk` | |
| `queue.round_robin_assigned` | `desk` | |
| `csat_config.updated` | `desk` | |
| `chat_interaction.received` | `integrations` | |
| `chat_link.unfurled` | `integrations` | |
| `bi_credential.created` | `dashboards` | |
| `bi_credential.rotated` | `dashboards` | |
| `bi_credential.revoked` | `dashboards` | |
| `analytics.rebuild_requested` | `dashboards` | |
| `security_level.preview_viewed` | `issues` | I |
| `sync_connector.reauth_required` | `syncer` | I |

## A2. Ordering scope override: `release.*` (owner decision B64-REL1, Dec 15 2026, Option A)

A release (a `versions` row, catalogue entity "release") can be scoped to the workspace, a team or a project, so a team ordering key does not exist for every release. Every `release.*` event is ordered by the release itself: ordering scope `E` (entity, the per-release sequence). Only the Ordering column changes; the emitter stays `planning`.

| Event | Emitter | Ordering |
|---|---|---|
| `release.created` | | `E` |
| `release.updated` | | `E` |
| `release.state_changed` | | `E` |
| `release.released` | | `E` |
| `release.issues_moved` | | `E` |
| `release.notes_updated` | | `E` |
| `release.notes_published` | | `E` |
| `release.deleted` | | `E` |
| `release.notes_unpublished` | | `E` |
| `release.notes_announced` | | `E` |

## A3. Consumer marker override: `member.joined` and `member.placeholder_claimed` (F25-U05, Michael's call derived from B93)

The seat consumer of billing (06 section on `seat.changed`, F25 RULE-21) needs `member.joined` and `member.placeholder_claimed` on the `events-config` topic, like `member.suspended|unsuspended|removed`, which already carry `CI`. Only the Other consumers column changes: it gains the `CI` marker in front of the existing text; the emitter stays `identity`. `member.type_changed` stays ignored (section C: `member_type` is immutable).

| Event | Emitter | Other consumers |
|---|---|---|
| `member.joined` | | `CI RT billing (seat count)` |
| `member.placeholder_claimed` | | `CI billing` |

## B. Decisions

| Subject | Decision | Rule applied |
|---|---|---|
| Missing emitter modules | Source rows named no module. Assigned the package that owns the entity: preferences and Phase 4 AI/loop events to `platform` (06 platform module, events.md 3.24); identity entities (`user`, `auth_identity`, `domain_join_rule`, `organization`, `instance_admin`) to `identity`; customer, queue and CSAT config to `desk` (events.md 3.13 and 3.15 default); chat events to `integrations` (3.19); BI credentials and rollup rebuild to `dashboards` (04 emitters `views`, `dashboards`, `rollups`; rollups run inside the dashboards package). Rows that do state a module are untouched; the merge also infers a module from other events of the same entity and flags those as `emitter_inferred`. | R12 (addenda complete the catalogue) and 00-conventions section 1 (module = Go package of the owning domain). |
| Missing visibility on F21/F22 rows | Those two addenda use the short column set without `Vis`. Both events are admin or operator facing, so `I`. | events.md 7 (internal unless the entity has a customer projection). |
| Webhook/notify cells spelled `-` | `-` and `—` are the same "none" value; normalised so they do not count as conflicts. | events.md 3.0 legend. |

## C. Cited names that are not catalogue events (alias or ignore)

Names found in `data-model/*.md` that are not registered. `alias` = name that maps to a registered event (the catalogue name wins, R12). `ignore` = documented as not emitted, or an artefact of `a|b` shorthand expansion.

| Cited name | Kind | Decision | Maps to or reason |
|---|---|---|---|
| `workflow.published` | event | alias | `config_version.published` (03 section 10: first-draft name, "NOT emitted"). |
| `status_deletion.started` | event | alias | `status.deleted` (03 section 10: dropped from first draft). |
| `status_deletion.completed` | event | alias | `status.deleted` (03 section 10: dropped from first draft). |
| `setting.changed` | event | alias | `setting.updated` (03 section 10: dropped from first draft). |
| `setting.reset` | event | alias | `setting.updated` (03 section 10: dropped from first draft). |
| `config_draft.created` | event | ignore | 03: drafts emit nothing. |
| `config_draft.updated` | event | ignore | 03: drafts emit nothing. |
| `field_config.reset` | event | ignore | 03: dropped from first draft, no longer emitted. |
| `field_config.recomputed` | event | ignore | 03: dropped from first draft, no longer emitted. |
| `blueprint.version_created` | event | ignore | 03: dropped from first draft, no longer emitted. |
| `cycle.ended` | event | alias | `cycle.cooldown_started` (04 section on cycles: replaces the earlier name). |
| `document.moved` | event | ignore | 04: "there is no `document.moved`", moves are `document.updated` with `changed`. |
| `issue_sla.started` | event | alias | `issue_sla.set` (05: "04's `issue_sla.started` is the catalog's `issue_sla.set`"). |
| `issue.removed` | event | ignore | Artefact of the shorthand `issue.share_added|removed` in 01's drop list (R1: `issue_share.*` replaces it). |
| `user.created` | event | ignore | 01: "There is no `user.created`/`user.updated` event"; `member.joined` is the creation signal. |
| `user.updated` | event | ignore | 01: same sentence as `user.created`. |
| `member.type_changed` | event | ignore | `member_type` is immutable per membership (01 section 1 rule); 06's seat consumer reacts to `member.joined`, `member.suspended`, `member.unsuspended`, `member.removed` and policy change, and `seat.changed` carries the result. |
| `release.published` | event | ignore | 06 request table: this is a draft notification type from 04, mapped to catalogue type `release_notes`; the event is `release.notes_published`. |
| `rule.archived` | event | ignore | 06 section on `rules`: "catalog has no `rule.archived`", rules use soft delete. |
