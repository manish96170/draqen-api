# Addendum F12: permissions (documents and collaborative editing)

No new permission atoms. F12 uses only: `doc.read`, `doc.create`, `doc.edit`, `doc.delete`, `doc.comment`, `doc.history.restore`, `doc.template.manage` (catalogue 2.9) and `doc.lock`, `doc.share_link.manage`, `doc.comment.moderate` (`addenda/04-permissions.md`). Cycle review documents additionally require `cycle.read` / `cycle.review.edit`; customer-scoped documents additionally require `customer.read`. Export of one's readable documents uses `doc.read`; workspace-wide export uses `export.workspace`.

## F12.K Plan key registered (owner decision Dec 10 2026, R-F12-17)
| Key | Min plan | Kind | Source or note |
|---|---|---|---|
| `docs.collab` | Enterprise (Free, Pro and Plus through the add-on `docs_collab`) | boolean | F12 R-F12-17 and RULE-41: live collaborative editing, default off; Enterprise includes it, other plans get it only through the add-on `docs_collab` (`workspace_addons`, F25 7.12); the setting `docs.collab.enabled` and the infra flag `features.collab` must also be on. Replaces the earlier alias to `documents` |
