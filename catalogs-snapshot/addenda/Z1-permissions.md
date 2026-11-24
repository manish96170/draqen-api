# Addendum Z1: permission atoms added by the owner-answer patch pass (Nov 17)

Checked against `catalogs/permissions.md` 2.18 and addenda 01-06, F01-F25 on Nov 17. Existing and reused unchanged: `instance.console.access`, `instance.settings.manage` (writes `customers.invite_any_domain`), `organization.read`, `organization.manage`, `comment.create.external`, `comment.create.internal`, `reports.*`. F25's draft name `instance.ban.manage` is **superseded** by the three `instance.account.*` atoms below (the feature doc is patched by its owner).

## Z1.1 Catalogue rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `instance.account.ban` | Ban a workspace or deployment account (state `banned`; every data endpoint denied); requires a reason; instance scope, not role-grantable | instance | - | internal | `instance_admin` | security | POST /v1/instance/workspaces/{id}/ban; Instance console > Bans |
| `instance.account.unban` | Re-enable a banned account (to `active` or `grace`), supersedes read-only exceptions; requires a reason | instance | - | internal | `instance_admin` | security | POST /v1/instance/workspaces/{id}/unban; Instance console > Bans |
| `instance.account.readonly.manage` | Grant or revoke read-only exceptions on a banned workspace, team or project (`allow_export` only with a reason) | instance | - | internal | `instance_admin` | security | POST/DELETE /v1/instance/workspaces/{id}/readonly-grants; Instance console > Bans > Read-only access |
| `instance.abuse.review` | List and review trial-abuse flags (dismiss or confirm); sees match kinds and scores only, never raw identifiers | instance | - | internal | `instance_admin` | security | GET/POST /v1/instance/trial-abuse-flags; Instance console > Trial-abuse flags |
| `instance.automation.review` | List, acknowledge and ignore automation/bot detections | instance | - | internal | `instance_admin` | security | GET/POST /v1/instance/automation-detections; Instance console > Bot detections |
| `org.grant.manage` | Create, change and revoke cross-company grants (share own organisation's issues, teams, projects with another organisation) | workspace | - | internal | `cross_company` | security | POST/PATCH/DELETE /v1/organization-grants; Admin > Organisations > Sharing |

## Z1.2 Default grants for the 12 built-in roles
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `instance.account.ban` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.account.unban` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.account.readonly.manage` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.abuse.review` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `instance.automation.review` | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A | N/A |
| `org.grant.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

## Z1.3 Machine-readable seed
```yaml
  - {id: "instance.account.ban", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.account.unban", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.account.readonly.manage", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.abuse.review", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "instance.automation.review", scopes: "N", conds: "-", mt: I, plan: instance_admin, audit: security, grants: "-", instance: true}
  - {id: "org.grant.manage", scopes: "W", conds: "-", mt: I, plan: cross_company, audit: security, grants: "OW AD"}
```
Dependencies: `"instance.account.ban": ["instance.console.access"]`, `"instance.account.unban": ["instance.console.access"]`, `"instance.account.readonly.manage": ["instance.console.access"]`, `"instance.abuse.review": ["instance.console.access"]`, `"instance.automation.review": ["instance.console.access"]`, `"org.grant.manage": ["organization.read"]`.

## Z1.4 Notes
- `org.grant.manage` also may be given to any role the Owner adds at scope organisation (F02 4.4); the grantor organisation's admin acts only on own organisation's scopes (service rule, not an atom condition). Incoming grants are read with `organization.read`.
- The ban atoms are separated (ban, unban, readonly) so a later split of operators is a list change, not a schema change (same rule as 01 3.28).
