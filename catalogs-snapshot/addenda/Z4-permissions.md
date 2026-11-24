# Addendum Z4: permission atoms for the collaboration-policy conflict resolution (Nov 19)

Checked against `permissions.merged.md` on Nov 19: **no new atom is needed.** The add-on write path (`workspace_addons`, `data-model/06` 13.5a) reuses `instance.plan.assign`. That atom is instance-scoped, plan `instance_admin`, not role-grantable and held only by the instance superadmin (F25 RULE-53). Reads use `instance.console.access` (instance) and `plan.usage.read` (workspace). `instance.addon.manage` was considered and rejected: a second atom would let the two diverge and F25 contract `addons.yaml` already pins `instance.plan.assign`. Editor-per-room values above 20 and the instance cap `docs.collab.instance_max_editors` are written with `instance.settings.manage` (instance superadmin only).

The merge reads no atom row from this file by design (no table).
