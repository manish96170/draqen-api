# Addendum F30: events added by `features/F30-archive-tiering.md`

Same table format as `catalogs/events.md` section 3.19 (domain `platform`; emitter module `archive`, a Go package under `internal/archive`). No event carries issue content. A read or restore-on-read of an archived issue emits nothing (it is a read); the metric `archive_restores` counts them. Existing events reused: `issue.updated` (never emitted for a stub), `setting.updated` (for `archive.after_days`), `workspace.deleted`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `archive.batch_completed` | one batch of `archive.tier_issues` made objects `live` (summary per batch, not per issue); `archive` | `run_id, manifest_id, period date, issue_count int, byte_size int, hot_rows_cleared int` | I | — | — | AU | N · W · AL |
| `archive.run_failed` | a run ended `failed` or `partial`, or was skipped for a reason other than the flag being off; `archive` | `run_id, state enum(failed,partial,skipped), reason enum(object_store_down,legal_hold,banned,verify_mismatch,lock_busy,internal), archived int, failed int` | I | — | NT: system_notice (admins) | AU AN | N · W · AL |
| `archive.object_deleted` | an archive object was removed (all issues erased, rewrite swap, workspace purge); `archive` | `manifest_id, reason enum(rewrite,empty,workspace_purge), issue_count int` | I | — | — | AU | N · W · AL |
| `archive.erasure_applied` | tombstones were applied by `archive.rewrite_object`; `archive` | `manifest_id, tombstones int, reason enum(erasure_request,retention_purge,legal_removal)` | I | — | — | AU | N · W · AL |
| `issue.cold_unarchived` | an admin restored an archived issue to hot storage; `archive` | `issue_id, number int, team_id, manifest_id, exempt_until ts` | I | — | — | AU | N · E · AL |
| `archive.stub_search_changed` | an admin changed `archive.stub_search_fields` (wizard apply at import start, or the archive settings page); `archive` | `version int, facets_added text[], facets_removed text[], excerpt_enabled bool, excerpt_chars int, source enum(import_wizard,admin_settings), est_object_reads int` | I | — | — | AU | N · W · AL |
| `archive.stub_rebuild_completed` | job `archive.rebuild_stubs` finished a version (state done or failed); `archive` | `version int, state enum(done,failed), issues int, object_reads int, duration_ms int` | I | — | NT: system_notice (admins, on failed) | AU AN | N · W · AL |

## Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `setting.updated.key` | `key` | `archive.after_days`, `archive.restore_cache_ttl_s`, `archive.include_in_search_default`, `archive.stub_search_fields` | F30 settings registry rows |
