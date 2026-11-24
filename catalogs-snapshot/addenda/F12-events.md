# Addendum F12: events (documents and collaborative editing)

No new event types. F12 uses `document.*`, `doc_template.*` and `comment.*` (target_type `document`) from `catalogs/events.md` 3.11 and `addenda/04-events.md` (`document.locked`, `document.unlocked`). Collaborative updates stay ephemeral (events 1.8).

Enum extensions requested (the integrator folds them in at catalogue merge, T5):

| Event | Enum | Add value | Reason |
|---|---|---|---|
| `export_job.requested` | `job.kind` | `documents` | subtree/workspace documents export (F12 section 4.3 `exportDocument`) |
| `share_link.created` | `link.resource_type` | `document` | document guest share links (data model 04 8.1 already allows `target_type='document'`) |
| `share_link.revoked` | (same) | `document` | same |
