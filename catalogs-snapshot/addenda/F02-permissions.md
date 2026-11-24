# Addendum F02: permission atoms for `features/F02-members-roles-access.md`

**New atoms: none.** Every operation of F02 maps to an atom that already exists in `catalogs/permissions.md` or `catalogs/addenda/01-permissions.md` (`member.update`, `member.merge`, `elevation.use`, `issue.share.customer`, `organization.read|manage`). Checked Nov 17.

## Traceability (extends 01 addendum section E)
| Operation | Atom(s) (any of) | Scope checked |
|---|---|---|
| List/get members, people panel | `member.read` | workspace (team/project filters) |
| Edit title, expiry, customer, organisation | `member.update` | workspace |
| Change base role / create assignment | `member.role.assign` (+ `member.admin.manage` for Admin, `member.owner.manage` for Owner) | target scope |
| Suspend / unsuspend / remove | `member.suspend` / `member.remove` | workspace |
| Approve / deny pending membership | `invitation.manage`; `member.invite.customer`; `customer.org.member.manage` (same_customer) | workspace / customer |
| Merge placeholder or duplicate | `member.merge` | workspace |
| Ownership transfer | `workspace.owner.transfer` + `member.owner.manage` | workspace |
| Seat usage | `member.invite`, `member.invite.guest`, `member.invite.customer`, `billing.read` | workspace |
| Invitations (internal / guest / customer) | `member.invite` / `member.invite.guest` / `member.invite.customer` | workspace, team, project, customer |
| Invitation list, resend, revoke, bulk | `invitation.manage` (customer admin: `customer.org.member.manage`) | workspace, team |
| Groups | `group.read`, `group.manage` | workspace |
| Matrix read | `role.read` | workspace |
| Draft edit, clone, delete, reset | `role.manage` (scoped overrides also `role.override.manage`) | workspace |
| Publish, diff | `role.publish` | workspace |
| Export / import role JSON | `role.import_export` | workspace |
| Issue shares | `issue.share.guest`, `issue.share.customer`, `issue.read` | issue scopes |
| Customer people (own org) | `customer.org.read`, `customer.org.member.manage` | customer (same_customer) |
| Organisations | `organization.read`, `organization.manage` | workspace |
| Own permissions / own explain | baseline (`me.*`) | n/a |
| Explain another user, draft what-if | `authz.explain.any` (+ `role.manage` for draft) | workspace |
| View as | `view_as.use` | workspace |
| Access requests | `access.request.create` (requester), `access.request.read`/`review` (approver) | workspace, team |
| Elevation | `elevation.use` (request), `elevation.grant` (approve/deny), `elevation.revoke`, `elevation.read` | workspace, team, project |
| Access reviews | `access_review.read`, `access_review.manage`, `access_review.export` | workspace |

## Checks that are not atoms (service rules)
- Escalation rule (RULE-14), self-approval ban, last-owner guard, fresh-auth requirement for owner/admin changes: enforced in code on top of the atoms above.
