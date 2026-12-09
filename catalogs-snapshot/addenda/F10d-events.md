# F10d events addendum (initiative resources, Dec 3 2026)

REQUIRED parity under the owner's rule D-B (no Linear feature cut), scheduled AFTER the first release; timing and shape are a proposal awaiting owner (W1B7-O9). Initiative resources (documents and links) reuse the `project_resources` row shape (`data-model/04` 5.7, F10 RULE-81). Checked against `catalogs/events.md`, addenda 01 to 06 and `F10*-events.md` on Dec 3 2026: the two names below do not exist. Format and legend as in `events.md` 3.0.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys (`IK · OS · Store`) |
|---|---|---|---|---|---|---|---|
| `initiative.resource_added` | link or file added under Resources of an initiative · `planning` | `resource {id, kind enum(link,file), title, url?, file_id?}` | I | Initiative/update | - | - | V · P · `planning_events` [initiative] |
| `initiative.resource_removed` | link or file removed from the Resources of an initiative · `planning` | `resource_id, kind, title` | I | Initiative/update | - | - | V · P · `planning_events` [initiative] |

Payload enum extensions: none. Permission: the existing `initiative.edit` (no new atom). No notification type.
