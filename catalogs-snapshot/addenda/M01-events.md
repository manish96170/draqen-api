# Addendum M01: event changes from the issue menu pass (batch 33, Dec 2 2026; proposals awaiting owner)

Sources: `features/F04` 4.13 and 5.1 (clone), `features/F10` (convert to project), `features/F09` 5.1 (favorite folders), `features/F17` (reminders). Same table format as `catalogs/addenda/F17-events.md` section F17.2. Bookkeeping events stay out of rules and webhooks (catalogue 1.6).

## M01.1 New events (5)
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `issue.cloned` | Make a copy (`POST /v1/issues/{ref}/clone`) succeeded; one per request after the `issue.created` events of the copy and of each copied sub-issue; `issues` | `source_issue_id uuid, new_issue_id uuid, sub_issue_count int, options {labels bool, project bool, cycle bool, assignees bool, dates bool, custom_fields bool, sub_issues bool, attachments bool, comments bool, relation_to_original bool}, skipped {labels int, fields int, attachments int, comments int}, change_group_id uuid` | I | — | — | AU | V · I · IE |
| `issue.converted` | an issue was converted into a project (`POST /v1/issues/{ref}/convert-to-project`, after the first release) or undone; `planning` | `issue_id uuid, to enum(project), project_id uuid, moved_issue_ids uuid[], undone bool, change_group_id uuid` | I | — | — | AU | V · I · IE |
| `favorite_folder.created` | `POST /v1/me/favorites/folders` created a folder; `views` | `folder {id, user_id, name, sort_key}` | I | — | — | RT (user channel) | A · U · OB |
| `favorite_folder.updated` | a folder was renamed or moved; `views` | `folder {id, user_id, name, sort_key}`, `changed str[]` | I | — | — | RT (user channel) | A · U · OB |
| `favorite_folder.deleted` | a folder was removed; its items returned to the root; `views` | `folder_id uuid, items_moved int` | I | — | — | RT (user channel) | A · U · OB |

## M01.2 Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `issue.created` | `source` | `clone` | issue created by Make a copy (server forced, like `convert`) |
| `favorite.added` | `favorite.folder_id` | `uuid?` | favorite placed in a folder (`favorites.folder_id`, `data-model/04` 10.1) |
| `favorite.reordered` | `favorite.folder_id` | `uuid?` | the move changed the folder (null = root) |
| `project.created` | `origin` | `issue_convert` | project made from an issue (F10-U45) |

## M01.3 Corrections
| Event | Correction | Reason |
|---|---|---|
| `reminder.set` | trigger reads "Remind me (menu, `Shift+H`) on an issue" instead of "`H` on an issue"; guard atom `me.reminders.manage` | batch 33 shortcut change W1B7-S1 and atom W1B7-R1 |
| `reminder.canceled` | trigger also covers "access lost at fire time" (`reason enum(user,fired_access_lost,issue_deleted)`) | F17 RULE-32 silent cancel |
