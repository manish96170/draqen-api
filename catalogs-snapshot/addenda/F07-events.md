# Addendum F07 (filters, search, views): events missing from `catalogs/events.md`

Source: `features/F07-filters-search-views.md` section 5. Table format and legends as `catalogs/events.md` 3.0 (columns Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `search.performed` | each `GET /v1/search` (sampled 1/10, batched, not via outbox; emitter `search`) | `query_hash str, query_len int, types str[], results int, capped bool, zero bool, took_ms int, quick bool, engine enum(pg,opensearch), query? str (only when workspace setting search.log_queries=true)` | I | — | — | AN | N · N · analytics only |
| `view.subscription_paused` | matcher auto-pauses a subscription after 5 consecutive compile/validation errors (emitter `views`) | `view_id, user_id, error_count int, last_error str` | I | — | NT: system_notice (the subscriber) | RT (user channel) | T · U · `planning_events` [view] |

No new notification types, permission atoms or job kinds in the catalogue enums (`search_reindex` already exists in the `job.started` kind enum; `views.match_tick`, `views.digest`, `search.prune_recents` are `jobs` table kinds registered through 06 Registry contributions).
