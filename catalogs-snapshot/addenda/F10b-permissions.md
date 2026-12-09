# F10b permissions addendum (initiative hierarchy, Dec 2 2026)

Owner-approved Dec 2 2026 (W1B7-O1, ADR-015 section 13). Checked against `catalogs/permissions.md` and addenda 01 to 06 and `F10-permissions.md` on Dec 2 2026: the atom below does not exist. Reading the hierarchy needs only `initiative.read`. The atom is a proposal awaiting owner (W1B7-H4); its default grants equal `initiative.edit`.

| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
|---|---|---|---|---|---|---|---|
| `initiative.relation.manage` | Add, remove and reorder parent-child links between initiatives (needs setting `planning.initiatives_enabled`) | workspace | - | internal | `core` | log | POST/PATCH/DELETE /v1/initiative-relations; Parents and Sub-initiatives pickers |

Default grant matrix:

| Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `initiative.relation.manage` | A | A | · | A | · | A | · | · | · | · | · | · |

Implication: `initiative.relation.manage` implies `initiative.read`.
