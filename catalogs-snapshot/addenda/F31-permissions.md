# Addendum B3 (round 3, batch 20): permission atoms

**New atoms: none.** Two names in `data-model/06` are not atoms:

| Name in 06 | What it is | Atom actually checked |
|---|---|---|
| `support.request_grant_by_id`, `support.revoke_grant_by_id`, `support.use_*` | SQL definer functions that write `support_access_grants` (06d 30.8, DEC-1) | `instance.operator.manage` for the superadmin path; the workspace owner approves through `workspace.owner.transfer`-class owner rights as in 06d; no `support.*` atom exists |
| `ops.outbox.debug` (draft name) | read-only inspection of the outbox from the operator console | `instance.health.read` (same mapping as the draft name `ops.jobs.read`, `catalogs/permissions.md` row "Queue and job inspection") |

Round 3 also introduced NOLOGIN database roles (`draqen_bulk_import`, `draqen_security_assign`, `draqen_security_override`, `draqen_visibility_override`, `draqen_support_access`); they are database roles, not atoms, and do not appear in `permissions.md`. The atoms that gate entry to them are unchanged: `import.bypass_gates` with a grant (F21), `security.level.assign`, `security.level.override`, `comment.visibility.override`.
