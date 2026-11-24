# Addendum F30: permission atoms added by `features/F30-archive-tiering.md`

Checked against `catalogs/permissions.md` and addenda 01-06, F01-F29 on Nov 20: `archive.manage` does not exist. Reading an archived issue needs only the atoms that read the hot issue (`issue.read`, plus the security-level predicate); there is no separate "read archive" atom, so archived and hot issues have identical visibility. Member types are internal only.

## F.1 Catalogue rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `archive.manage` | Enable archive tiering, set `archive.after_days`, see runs and manifests, run the job now, unarchive an issue (restore to hot), choose what stays searchable for archived issues (`archive.stub_search_fields`, also in the migration wizard step) and trigger the stub rebuild | workspace | - | internal | `archive_tiering` | security | GET and PATCH /v1/archive/settings, GET /v1/archive/runs, POST /v1/archive/runs, POST /v1/issues/{id}/unarchive-cold, GET /v1/archive/manifests; Admin > Data > Archive |

Plan key registration (entitlement keys not in `permissions.md` 1.7):
| Key | Min plan | Source or note |
|---|---|---|
| `archive_tiering` | Plus | F30 D-F30-6: Free keeps everything hot (limits are small); the feature flag `features.archive` must also be on |

## F.2 Default grants for the 12 built-in roles
Owner and Admin only.
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `archive.manage` | A | A | · | · | · | · | · | · | · | · | · | · |

## F.3 Machine-readable seed
```yaml
  - {id: "archive.manage", scopes: "W", conds: "-", mt: I, plan: archive_tiering, audit: security, grants: "OW AD"}
```
Dependencies (`Atom | Requires`):
| Atom | Requires |
|---|---|
| `archive.manage` | `workspace.settings.edit` |

## F.4 Notes
- `features.archive` is an instance/workspace feature flag (default off). `archive.manage` can read the settings even when the flag is off but cannot start a run.
- The migration wizard step "What stays searchable after archive" is shown only to actors who hold `archive.manage` on an entitled workspace (F21 RULE-57); others import with the defaults. Searching archived issues needs no extra atom (`issue.read` and the visibility predicate).
- Unarchive is an admin action only; ordinary users read archived issues but never restore them.
