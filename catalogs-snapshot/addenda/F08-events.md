# Addendum F08 (team issues page: list, board, layouts): event deltas and realtime types

Source: `features/F08-list-board-layouts.md`. Row format = catalogue section 3.0 (Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys). F08 adds **no new event names** and **no permission atoms** (no `F08-permissions.md`).

## A. Payload extensions to existing events

| Event | Added payload fields | Reason |
|---|---|---|
| `issue.reordered` | `batch_id uuid?` (set when one reorder request moved several issues), `change_group_id uuid` | Group the per-issue events of one drag; lets undo and the sync engine collapse them |
| `issue.batch_applied` | `change_group_id uuid` (client generated, shared by chunks of one bulk action), `atomic bool` | Several chunks of one bulk action share one undo group; `results_ref` stays the idempotency record id |

Both are additive and optional; consumers ignore unknown fields (catalogue rule). Visibility, webhook mapping (`issue.reordered` has none), notification behaviour (none) and keys are unchanged.

## B. change_log entity types (realtime, section 4.4 of the catalogue)

| entity_type | action | audience | scope | Notes |
|---|---|---|---|---|
| `view_user_state` | `create`, `update`, `remove` | self (`audience: {user_id}`) | `{saved_view_id}` | Own per-view display override (`saved_view_user_state`, requested from domain 04); delivered by `GET /v1/sync` and SSE so the same user's other devices update; never visible to other users |

## C. Registry contributions (for 06 consolidation)
Job kind `issues.rebalance_sort_keys` (queue `dq-jobs-bulk`, owner F08/issues module); settings keys `issues.list.default_group_by`, `issues.list.default_layout`, `issues.list.show_sub_issues`, `issues.board.wip_mode` (declared in F08 section 3.2 R-F08-4).
