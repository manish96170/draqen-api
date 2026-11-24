# Addendum B3 (round 3, batch 20): events named in `data-model/06` sections 14 and 29 and not yet in the catalogue

Source: `data-model/06-automation-integrations-platform.md` 14.3 (partition upkeep, DEC-3) and 14.5 (erasure registry). Same column format as `catalogs/addenda/F17-events.md` section F17.2. Bookkeeping events stay out of rules and webhooks (catalogue 1.6).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `system.partition_default_used` | the daily job `system.partitions` finds rows in the `DEFAULT` partition of a PART-M or PART-D table (a partition was missing); `system` | `table text, row_count bigint, oldest_created_at ts, action enum(moved,alarm_only)`; `workspace_id` null (instance scope) | I | — | — | AU | T · N · OB (IK `system.partition_default_used:{table}:{day}`) |
| `erasure.completed` | the redaction job finishes an erasure request across every registered target (`erasure_targets`, 06 14.5), including a key delete for archive frames; `erasure` | `request_id uuid, subject_type enum(user,issue,workspace), targets_done int, targets_skipped_legal_hold int, completed_at ts`; ids only, no names or emails | I | — | — | AU | T · N · OB (IK `erasure.completed:{request_id}`) |
