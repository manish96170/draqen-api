# Merge fixes: permission atoms (generated findings of `catalogs/tools/merge.py`, decided with `data-model/99-reconciliation.md`)

This file is read last by the merge and is authoritative for every id it mentions (a row or grant line here wins over base and other addenda). Same table formats as `catalogs/permissions.md`. Do not put new feature atoms here: new atoms go in the feature's own `F<NN>-permissions.md`. This file holds only decisions taken while merging.

Role codes: OW AD DV DL QA PM SA SL VW CA CU GU.

## A. Default grants for atoms that arrived without a grant row, and decided grant overrides

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `project.subscriber.manage` | A | A | · | A | · | A | · | · | · | · | · | · |
| `issue.delete` | A | A | · | A | · | · | · | · | · | · | · | · |
| `export.view` | A | A | · | A | · | A | · | A | · | · | · | · |
| `rule.create` | A | A | · | · | · | A | · | · | · | · | · | · |
| `rule.edit` | A | A | · | · | · | C:o | · | · | · | · | · | · |
| `rule.delete` | A | A | · | · | · | C:o | · | · | · | · | · | · |
| `rule.publish` | A | A | · | · | · | · | · | · | · | · | · | · |
| `rule.enable` | A | A | · | · | · | C:o | · | · | · | · | · | · |

## B. Requires added

| Atom | Requires |
|---|---|
| `project.subscriber.manage` | `project.read` |

## C. Decisions

| Subject | Decision | Rule applied |
|---|---|---|
| `project.subscriber.manage` grants | F10 stated the default grants as prose only ("OW A, AD A, DL A, PM A, others none"), so the merge saw no grant row. Registered those grants as written, plus `requires project.read` from the F10 "Implication" line. | R12: addendum rows are the only place to add grants; F10 text is the owner's statement. |
| `issue.delete` default | Owner, Admin and Developer lead only; Developer, QA, Support agent lose `C:o`; PM and Support lead lose the plain `A`. Others archive instead (`issue.archive` unchanged). | Round 3 (interview patches) over catalogue 3.3: addendum 01 section F table (answers D-perm-13), confirmed by 02 section P02.2. |
| `export.view` default | Viewer removed. Owner, Admin, Developer lead, Product manager, Support lead keep it. | D-perm-6 as applied by addendum 01 section F and addendum 04. |
| `rule.create/edit/delete/publish/enable` for DL and SL | Cells removed for Developer lead and Support lead; they keep `rule.read`, `rule.test`, `rule.run.read`, `rule.template.use` and gain the capability only through `rule.manage.team` (registered in addendum 06, DL and SL `A`, effective only when team setting `rules.leads_can_manage` is true). PM cells unchanged. | D-perm-10 and P01 (addendum 01 section F): deny-by-default for leads until an admin enables delegation. |
| `instance.*` and `rule.manage.team` grant cells `N/A` and `A*` | Not conflicts: `N/A` means not role-grantable (instance scope), normalised to `·`; `A*` means allowed subject to a setting gate, normalised to `A` and the gate is carried as `setting_gate` in `permissions.merged.yaml`. | Catalogue 1.9 (instance atoms are never role-grantable); D-perm-10. |

## D. Cited names that are not catalogue atoms (alias or ignore)

Names found in `data-model/*.md` that are not registered. `alias` = old or shorthand name that maps to a registered atom (data-model owner fixes the text on its next edit; the catalogue name wins, R12). `ignore` = not an atom (setting key, tooling carrier, or a name the doc itself says does not exist).

| Cited name | Kind | Decision | Maps to or reason |
|---|---|---|---|
| `comment.read` | atom | ignore | Prose shorthand for the pair `comment.read.external` / `comment.read.internal` (01 section on `authz.Plan`). |
| `issue.comment.internal.read` | atom | alias | `comment.read.internal` (draft spelling in 00-conventions example and 06 export options). |
| `config.draft.edit` | atom | ignore | 03 section 9: removed, domain edit atoms apply to drafts. |
| `customer.members.manage` | atom | alias | `customer.org.member.manage` (01 resolved request 05 R-1c: modified). |
| `instance.config.manage` | atom | alias | `instance.settings.manage` (01 section 3.9 and P01: same capability, catalogue name wins). |
| `issue.share` | atom | alias | `issue.share.guest` (99 S7 wording; customer sharing is `issue.share.customer`, both exist). |
| `sla.manage` | atom | ignore | 99 S4: `sla.manage` is not an atom, `sla.policy.manage` is. |
| `team.inherit.access` | atom | ignore | Team setting key (03 registry), not an atom. |
| `field.read` | atom | alias | `field.<key>.view` (carrier atom of the `permission_atoms` generator table in 01, tooling name only). |
| `field.edit` | atom | alias | `field.<key>.edit` (carrier atom of the generator table in 01, tooling name only). |
| `workflow.transition.use` | atom | alias | `workflow.transition.<from>.<to>` (carrier atom of the generator table in 01, tooling name only). |
| `issue.share.manage` | atom | ignore | 01 request table (R1): 02's `issue.share.manage` is dropped; the atoms are `issue.share.guest` and `issue.share.customer`. |
