# Addendum F12: permissions (documents and collaborative editing)

No new permission atoms. F12 uses only: `doc.read`, `doc.create`, `doc.edit`, `doc.delete`, `doc.comment`, `doc.history.restore`, `doc.template.manage` (catalogue 2.9) and `doc.lock`, `doc.share_link.manage`, `doc.comment.moderate` (`addenda/04-permissions.md`). Cycle review documents additionally require `cycle.read` / `cycle.review.edit`; customer-scoped documents additionally require `customer.read`. Export of one's readable documents uses `doc.read`; workspace-wide export uses `export.workspace`.
