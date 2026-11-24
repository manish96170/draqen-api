# Addendum F29: permission atoms added by `features/F29-code-reviews.md`

Checked against `catalogs/permissions.md` (git group 2.x: `issue.git_link.*`, `git.branch.create`, `integration.git.manage`, `team.settings.git.edit`) and addenda 01-06, F01-F28 on Nov 18: none of the nine atoms below exists. Scopes are workspace, team and project (a PR belongs to the team of its repo link and optionally the project of its primary linked issue; there is no separate repo scope: repo access is `git_repo_links.team_id`). Member types are internal only: customers, guests and app users without a human principal get `404` on every F29 endpoint. Provider-side rights (read, comment, approve, merge) are a **second** key checked with the user's own provider token and never replaced by these atoms.

## F.1 Catalogue rows
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `review.read` | See the Reviews list, PR overview (metadata, reviewers, checks, size, labels, risk, stack), the PR panel on issues, snooze and mark seen; no code | workspace,team,project | - | internal | `reviews` | none | GET /v1/reviews, /v1/reviews/counters, /v1/reviews/{id}, /v1/issues/{id}/pull-requests; Reviews sidebar, PR panel |
| `review.code.read` | Read code of a PR: changed files, diffs, commits, review threads, AI guide (also needs repo code access, mode full or higher, a linked provider account) | workspace,team,project | - | internal | `reviews` | none | GET /v1/reviews/{id}/files, /files/diff, /commits, /threads, /guide; PR page Files and Guide tabs |
| `review.comment` | Start or reply to review threads, edit or delete own comments, react, resolve threads, edit provider labels, mark ready, request a guide | workspace,team,project | - | internal | `reviews` | log | POST /v1/reviews/{id}/threads, PUT .../resolution, .../comments, .../reactions, .../labels, POST .../ready, POST .../guide |
| `review.approve` | Submit an approving or changes-requested review | workspace,team,project | - | internal | `reviews` | log | POST /v1/reviews/{id}/submit (approve, request_changes); submit review popover |
| `review.merge` | Merge, queue or enable auto-merge from Draqen (also needs provider merge rights, checked live) | workspace,team,project | own_only | internal | `reviews` | log | POST /v1/reviews/{id}/merge; merge dialog |
| `review.manage` | Resync PRs, edit repo review settings (category overrides, trusted extension authors, merge-from-Draqen switch, secret-scan override), set `reviews.mode` at team or project scope, see the `all` tab of a team | workspace,team,project | - | internal | `reviews` | log | POST /v1/reviews/{id}/resync, PATCH /v1/review-settings/repos/{id}, `tab=all`; Team and Project > Code reviews |
| `review.code_access.manage` | Enable or disable code access per repository, give AI consent, purge cache, enable the shared token cache | workspace,team | - | internal | `reviews` | security | PUT /v1/review-settings/repos/{id}/code-access, POST /v1/review-settings/cache/purge, GET /v1/review-settings/repos; Admin > Code reviews |
| `review.preferences` | Own review preferences and own provider account links | workspace | - | internal | `reviews` | none | GET and PATCH /v1/me/review-preferences, /v1/me/review-accounts*; Preferences > Code reviews |

Plan key registration (entitlement keys not in `permissions.md` 1.7):
| Key | Min plan | Source or note |
|---|---|---|
| `reviews` | Pro | F29: Reviews list and in-app diff review; Free keeps the plain F20 PR links |
| `reviews_ai` | Plus | F29: AI guided review and Draqen risk score; consumes `ai.tokens_per_month` |

## F.2 Default grants for the 12 built-in roles
Developer lead holds `review.merge` unconditionally; Developer holds it only for PRs they authored (`own_only`, D-F29-4). Viewer sees the list but never code (D-F29-3). QA reads and comments but does not approve or merge. Support and customer roles have nothing.
| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `review.read` | A | A | A | A | A | A | · | · | A | · | · | · |
| `review.code.read` | A | A | A | A | A | · | · | · | · | · | · | · |
| `review.comment` | A | A | A | A | A | · | · | · | · | · | · | · |
| `review.approve` | A | A | A | A | · | · | · | · | · | · | · | · |
| `review.merge` | A | A | C:o | A | · | · | · | · | · | · | · | · |
| `review.manage` | A | A | · | A | · | · | · | · | · | · | · | · |
| `review.code_access.manage` | A | A | · | · | · | · | · | · | · | · | · | · |
| `review.preferences` | A | A | A | A | A | A | · | · | A | · | · | · |

## F.3 Machine-readable seed
```yaml
  - {id: "review.read", scopes: "WTP", conds: "-", mt: I, plan: reviews, audit: none, grants: "OW AD DV DL QA PM VW"}
  - {id: "review.code.read", scopes: "WTP", conds: "-", mt: I, plan: reviews, audit: none, grants: "OW AD DV DL QA"}
  - {id: "review.comment", scopes: "WTP", conds: "-", mt: I, plan: reviews, audit: log, grants: "OW AD DV DL QA"}
  - {id: "review.approve", scopes: "WTP", conds: "-", mt: I, plan: reviews, audit: log, grants: "OW AD DV DL"}
  - {id: "review.merge", scopes: "WTP", conds: "o", mt: I, plan: reviews, audit: log, grants: "OW AD DV~o DL"}
  - {id: "review.manage", scopes: "WTP", conds: "-", mt: I, plan: reviews, audit: log, grants: "OW AD DL"}
  - {id: "review.code_access.manage", scopes: "WT", conds: "-", mt: I, plan: reviews, audit: security, grants: "OW AD"}
  - {id: "review.preferences", scopes: "W", conds: "-", mt: I, plan: reviews, audit: none, grants: "OW AD DV DL QA PM VW"}
```
Dependencies (`Atom | Requires`):
| Atom | Requires |
|---|---|
| `review.code.read` | `review.read` |
| `review.comment` | `review.code.read` |
| `review.approve` | `review.comment` |
| `review.merge` | `review.approve` |
| `review.manage` | `review.read` |
| `review.code_access.manage` | `review.read` |
| `review.preferences` | `review.read` |

## F.4 Notes
- Setting `reviews.mode` at workspace scope uses the existing `workspace.settings.edit` path of the settings registry (`writer=workspace_admin`); team and project scope need `review.manage` at that scope.
- The Developer `C:o` merge condition means "author of the PR" (mapped through the user's linked provider account); a Developer without a linked account cannot merge.
- `review.code_access.manage` is also required to switch `reviews.shared_token_cache` (together with the instance flag), because it changes where code is held.
