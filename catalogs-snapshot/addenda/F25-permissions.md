# Addendum F25: permission atoms added by `features/F25-billing-plans-instance-admin.md`

Checked against `catalogs/permissions.md` 2.18 and addenda 01-06 on Nov 17: `billing.read`, `billing.manage`, `plan.usage.read`, `instance.console.access`, `instance.workspace.manage`, `instance.settings.manage`, `instance.plan.assign`, `instance.license.manage`, `instance.health.read`, `instance.user.manage`, `instance.audit.read` (2.18) and `instance.voucher.manage` (addendum 06) already exist and are used unchanged. One atom is new.

## F.1 Catalogue rows (extends 2.18)
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `instance.usage.read` | Read instance-wide usage aggregates (per plan, per workspace metrics, seats, storage); metadata only, never tenant content; instance scope, not role-grantable | instance | - | internal | `instance_admin` | none | GET /v1/instance/usage, GET /v1/instance/workspaces/{id}/usage; Instance console > Usage |

## F.2 Default grants for the 12 built-in roles
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `instance.usage.read` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |

## F.3 Machine-readable seed
```yaml
  - {id: "instance.usage.read", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: none, grants: "-", instance: true}
```
Dependencies: `"instance.usage.read": ["instance.console.access"]`.

## F.4 Notes on existing atoms (no change, recorded for implementers)
- `billing.read` and `billing.manage` stay Owner-only by default (catalogue 2.18); Admins have `plan.usage.read` only.
- Free plan behaviour "all internal members act as Admin" is an authz hook (`members_all_admin` entitlement), **not** a grant change: `billing.*` and instance atoms are excluded from it.
