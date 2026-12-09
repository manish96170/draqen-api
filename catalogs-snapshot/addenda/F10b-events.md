# F10b events addendum (initiative hierarchy, Dec 2 2026)

Owner-approved Dec 2 2026 (W1B7-O1): initiatives may have multiple parents (`data-model/04` 5.15 `initiative_relations`, ADR-015 section 13). Checked against `catalogs/events.md`, addenda 01 to 06 and `F10-events.md` on Dec 2 2026: the two names below do not exist. Format and legend as in `events.md` 3.0 (columns Event | Trigger | Payload | Vis | WH | NT/RL | Other | Keys). Reordering a child under a parent reuses `initiative.updated` (on the parent, `changed[]` contains `child_order`); no third event.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys (`IK · OS · Store`) |
|---|---|---|---|---|---|---|---|
| `initiative.parent_added` | `POST /v1/initiative-relations` succeeded (child attached under a parent) · `planning` | `relation {id, parent_initiative_id, child_initiative_id, sort_key}, levels_above int, levels_below int` | I | InitiativeRelation/create | - | RT AN | V · P · `planning_events` [initiative] (IK `initiative.parent_added:{relation_id}`) |
| `initiative.parent_removed` | `DELETE /v1/initiative-relations/{id}` succeeded (neither initiative is deleted) · `planning` | `relation_id, parent_initiative_id, child_initiative_id` | I | InitiativeRelation/remove | - | RT AN | V · P · `planning_events` [initiative] (IK `initiative.parent_removed:{relation_id}`) |

Payload enum extensions: none. Consumer notes: `analytics` reads both events to refresh rollup caches (none stored today); the sync engine emits an `InitiativeRelation` change packet (`ui/data-access.md`); no notification type (the owner of an initiative sees the change in its history tab). The `planning_events` history is written twice per event (child viewpoint and parent viewpoint, same `change_group_id`).
