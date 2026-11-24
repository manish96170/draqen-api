# Addendum Z5: events added by the spike patch pass (Nov 19)

Source: `features/F12` section 12.15 (spike S2b), `data-model/04` 13.12 (`doc_edit_requests`). Same table format as `Z4-events.md`. Lock state, drafts and polling need **no other events**: the lock rides the `document` sync delta, drafts and heartbeats emit nothing, and `team_issue_counts` reconciliation (job `issues.reconcile_team_counts`) emits no catalogue event (it logs drift and increments the metric `issues_team_counts_drift`). Permissions need **no new atom**: `doc.edit` (acquire, request, draft), `doc.lock` (admin takeover) are reused (no `Z5-permissions.md` is needed).

## Z5.1 Lock takeover audit (1), emitter `content`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `document.edit_lock_taken_over` | a requester takes the edit lock from a holder who did not hand it over: request timeout (`reason=timeout`, grant on timeout), expired lock (`expired`), idle holder (`idle`) or admin (`admin`, needs `doc.lock`, reason required); the previous holder's draft is kept; `content` | `document_id, previous_holder_id uuid?, new_holder_id uuid, reason enum(timeout,expired,idle,admin), epoch int, request_id uuid?` | I | — | — | AU | V · E · `planning_events` [document] |
