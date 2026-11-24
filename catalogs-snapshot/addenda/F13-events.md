# Addendum F13 (knowledge base feature): events missing from `catalogs/events.md` and `addenda/04-events.md`

Source: `features/F13-knowledge-base.md`. Row format = catalogue 3.11 (Event | Trigger | Payload extras | Vis | WH | NT·RL | Other | Keys). **2 new events**, 0 new permission atoms (no `F13-permissions.md`: every operation maps to an existing atom, see F13 section 6).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `kb_article.publish_failed` | scheduled publish fired (`planning.claim_due_kb_publications`) but a publish gate failed at fire time (audience wider than category, empty body, machine-translated draft not human-reviewed, entitlement lost, reviewer approval missing); `scheduled_publish_at` is cleared | `article_id, version_id, reason enum(audience_exceeds_category,empty_body,machine_translation_unreviewed,review_required,entitlement_missing,category_missing,slug_conflict), scheduled_for ts` | I | — | NT: system_notice (article owner, author) | RT | N · E · `kb_events` [`planning_events` entity_kind `kb_article`] |
| `kb_article.translation_stale` | source article published a new version while a translation (same `translation_group_id`, `source_article_id` = source) still derives from an older source version (`kb_article_versions.source_version_id` <> source `published_version_id`) | `article_id` (the translation), `group_id, language, source_article_id, source_version_id` | I | — | NT: system_notice (translation owner) | RT | A · E · `kb_events` |

Consumers added to existing events (no new rows): `kb_article.published` is also consumed by the F13 `kb-translation-stale` consumer (queue `events-index`, emits `kb_article.translation_stale`) and by the category counter consumer (`kb_categories.article_count`); `kb_article.status_changed` (`in_review`) notifies reviewers.

## Registry contributions (for 06 consolidation, R18)
| Registry | Entry |
|---|---|
| Job kinds (silent, `event_kind` null) | `kb.stats_flush` (queue `jobs-maintenance`, every minute), `kb.publish_due` (`jobs-maintenance`, via `tick-expiry`), `kb.review_due_scan` (`tick-daily`), `kb.deflection_sweep` (`tick-daily`), `kb.search_log_aggregate` (`tick-daily`), `kb.counts_refresh` (event-driven, debounce 30 s), `kb.site_full_render` (queue `events-publish`, user-visible kind `report_render` is NOT used; silent) |
| Retention keys | `kb_event_buffer` 2 days; `kb_search_log` 180 days (04); `kb_deflections` 365 days (04); `kb_feedback` 2 years (04) |
| Settings keys (03 registry, workspace scope) | `kb.require_review` (bool, default false), `kb.insert_excerpt_max_blocks` (int, default 12), `kb.deflection_enabled` (bool, default true), `kb.search_log_enabled` (bool, default true) in addition to 04's `kb.public_enabled`, `kb.default_language`, `kb.review_due_days`, `kb.log_ticket_titles` |
| Entitlement keys | none new (`kb`, `kb_public`, `translation`) |
