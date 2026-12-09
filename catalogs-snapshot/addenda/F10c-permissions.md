# F10c permissions addendum (project-initiative links, Dec 3 2026)

Owner-approved Dec 3 2026 (W1B7-Q1, `data-model/04` 5.16, ADR-015 section 13.6). Checked against `catalogs/permissions.md`, addenda 01 to 06, `F10-permissions.md` and `F10b-permissions.md` on Dec 3 2026: the atom below does not exist. Reading links needs only `initiative.read` (and `project.read` on the project). The atom is a proposal awaiting owner (same default grants as `initiative.relation.manage` and `initiative.edit`).

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `initiative.project.manage` | Add, remove and reorder the projects of an initiative (needs setting `planning.initiatives_enabled` and `project.read` on the project) | workspace | - | internal | `core` | log | POST/DELETE /v1/projects/{id}/initiatives/{initiative_id}; POST/DELETE/PATCH /v1/initiatives/{id}/projects; project Initiatives property; initiative Projects tab |

Default grant matrix:

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `initiative.project.manage` | A | A | · | A | · | A | · | · | · | · | · | · |

Implication: `initiative.project.manage` implies `initiative.read`.
