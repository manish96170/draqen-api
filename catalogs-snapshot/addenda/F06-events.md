# Addendum F06: events and catalogue errata requested by `features/F06-workflow-fields-gates.md`

Same table format as `catalogs/events.md` section 3 (and `addenda/03-events.md`). Only two rows are new; everything else F06 emits already exists in the catalogue or `addenda/03-events.md`.

## A. New events (1)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `gate.overridden` | a user holding `gate.override` (or the importer with `import.bypass_gates` when row-level audit is on) saved a change that failed one or more gates, supplying a reason; evaluation result recorded · `gates` (F06 evaluator, written in the same transaction as the issue change) | `IssueRef, transition {from_status_id, to_status_id}, gate_ids uuid[], gate_types str[], reason str (1..500), via enum(ui,drag,api,bulk,rule,git,macro,import), actor_type str` | I | - | NT: system_notice (team owners, only when reason is set by a non-owner) | AU AN | N · I · AL |

## B. Catalogue errata requested

| Event | Correction | Reason |
|---|---|---|
| `job.started.job.kind` enum | add `workflow_rebind` (job `workflow.rebind_run`), `field_index_build` (job `fields.index_build`), `field_recompute` (job `fields.recompute`) | job kinds listed in F06 section 8.9; `status_replace`, `field_convert`, `field_backfill`, `visibility_recompute` already exist and are reused for `status_deletion.run`, `fields.convert`, `fields.backfill` |
| `gate.failed` | emitted **detached** (outbox write on a separate short transaction after the issue transaction rolled back); payload adds `gates [{gate_id, gate_type}]` (all failing gates of that attempt, `gate_id`/`gate_type` of the primary remain) | the issue transaction is rolled back on `gate_failed`, so a transactional outbox row would vanish |
| `gate.failed.missing[].reason` | enumerate: `required, invalid, not_exempt, role_not_allowed, no_merged_pr, comment_missing, comment_too_short, comment_not_new, unknown_gate_type` | F06 section 4 |
| `status.updated` / `status.created` | no further change beyond `addenda/03-events.md` section B | already requested by 03 |
