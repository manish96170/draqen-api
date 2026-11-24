# Catalogues: permission atoms and events

Two catalogues are the binding name sources for every domain file, feature doc and UI page:

| File | Role |
|---|---|
| `permissions.md`, `events.md` | Base catalogues (v0.1, hand-written, frozen). Not edited any more. |
| `addenda/*-permissions.md`, `addenda/*-events.md` | Additions and errata from domains (`01`-`06`) and features (`F<NN>`), one pair per owner. |
| `addenda/00-merge-fixes-permissions.md`, `00-merge-fixes-events.md` | Decisions taken while merging (conflicts, missing grants, missing emitters, aliases). Read last, authoritative for the ids they mention. |
| `tools/merge.py` | The merge (Python 3 standard library only). |
| `permissions.merged.yaml`, `events.merged.yaml` | **Generated** machine-readable source (one record per atom or event). |
| `permissions.merged.md`, `events.merged.md` | **Generated** readable catalogues (tables per group, grant matrix, totals). |
| `MERGE-REPORT.md` | **Generated** report: counts, conflicts, errors, unresolved items. |

Never edit the generated files. Re-run the merge instead.

## Workflow for a feature doc (`features/F<NN>-*.md`)

1. Check that every atom and event you name exists: search `permissions.merged.md` and `events.merged.md` (or `grep -n '"the.name"' *.merged.yaml`).
2. Missing names go into **your own** addenda, never into base files or other addenda:
   - `catalogs/addenda/F<NN>-permissions.md`
   - `catalogs/addenda/F<NN>-events.md`
3. Use the exact table formats below. One file may contain several tables; the merge finds tables by header, so headings and prose are free.
4. Run `python3 catalogs/tools/merge.py` from `docs/` (any directory works). Add `--check` to get exit code 1 when anything is open.
5. Open `catalogs/MERGE-REPORT.md` and make sections 2, 4, 5, 6 and 7 empty (see "Reading the report"). Fix the cause in your addendum. Use `00-merge-fixes-*` only when the cause is a cross-file decision you cannot make in your own file; add a row to its `Decisions` table citing the rule (`data-model/99-reconciliation.md`).
6. Commit the addenda and the regenerated files together.

The run is idempotent: unchanged inputs give byte-identical outputs (no timestamps).

## Table formats the merge reads

**Atom rows** (header must start with `Atom` and contain `Scopes`):

```
| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) |
| `thing.action` | text | workspace,team | own_only | internal/customer | `core` | log | POST /v1/things; UI |
```
Scopes: workspace, team, project, issue_type, customer, label, instance. Conds: `own_only`, `same_customer`, `status_category_in` or `-`. Member types: `internal`, `customer`, `guest` joined by `/`. Audit: `none`, `log`, `security`. Plan: an entitlement key from `permissions.md` 1.7 or a key you register with a `Key | Min plan | Source or note` table.

**Default grants for the 12 roles** (header `Atom | OW | AD | DV | DL | QA | PM | SA | SL | VW | CA | CU | GU`): cells `A` allow, `·` or `-` not granted, `C:o` / `C:c` / `C:k` / `C:ock` conditional, `O` open (dynamic atoms), `D` deny, `N/A` not role-grantable (instance atoms), `A*` allowed subject to a setting gate. **Every new atom needs a grant row** (all `·` is fine for internal-only admin atoms); otherwise section 7 of the report lists it as MISSING. Customer and guest cells must be `·` unless the atom's member types include them.

**Optional seed rows** (inside a ```yaml block, same grammar as `permissions.md` section 4): `- {id: "x.y", scopes: "WT", conds: "-", mt: I, plan: core, audit: log, grants: "OW AD"}` (a setting gate is written `conds: "setting:<key>"`). If you give both a table and a seed row they must agree (otherwise a conflict). `requires` come from a `Atom | Requires` table or from `"x.y": ["a.b"]` lines in a yaml block.

**Event rows** (header starts with `Event` and contains `Trigger`):

```
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
| `thing.created` | what happens; `module` | `thing {...}` · `{changed}` | I | — | — | AU | V · E · OB |
```
- Name each event `<entity>.<verb>` in past tense, lowercase snake_case. `a.created|updated` shorthand is expanded.
- End the trigger cell with the emitter module in backticks (`; \`desk\``) or write `emitter \`desk\``. A missing emitter is inferred from the same entity when possible, otherwise reported.
- `Vis` is `I` or `C:P-<profile>`. `Keys` is `idempotency-key · ordering-scope · store` (see `events.md` 3.0). The short column set of F21/F22 (`Event | Trigger | Payload | Order | Webhook | Notify / Rule | Consumers | Idempotency key / store`) is also accepted, but it has no `Vis` column, so state visibility in a fix row.

**Amendments to existing events** (header `Event | Field | Added value | Why`, `Event | Extension | Reason`, `Event | Amendment`, `Event | Correction | Reason`): each row is attached to the named event(s) (`enum_extensions` in `events.merged.yaml`, listed in `events.merged.md`). The event must exist; a field suffix such as `gate.created.type` and a trailing wildcard `email_message.*` are resolved. A row that talks about something that is not an event must say "not an event".

## Reading the report

| Section | Must be | Meaning and fix |
|---|---|---|
| 1 Summary | n/a | Counts of atoms, events, keys, per-source first definitions. |
| 2 Open conflicts | empty | Same id defined twice with different content (or table vs seed). Fix your row, or make a decision row in `00-merge-fixes-*` (listed in section 3 afterwards). |
| 3 Resolved by fixes | n/a | Audit trail of overrides. |
| 4 Validation errors | empty | Naming rules (`data-model/00-conventions.md` section 4), enumerations, unregistered plan keys, member-type ceilings, grants with conditions the atom does not declare, `requires` targets, events without emitter or visibility. Verb-tense warnings are listed but do not count. |
| 5 Enum extensions | all `applied` | Every extension row resolved to an event. |
| 6 Cited but unregistered | empty | Names in `data-model/*.md` (heuristic scan, add `--scan features ui` to widen) that the catalogues do not know. Register them in your addendum, or if the doc intentionally uses an old or non-catalogue name, add a row to the `Cited name` table of the fix file (`alias` to a registered name, or `ignore` with the reason). |
| 7 Addendum atoms and grants | no MISSING | Atoms from addenda with the default grants for the 12 roles. |
| 8 Decisions | n/a | Copied from the fix files. |

## Conflict rules (what the fix files decide)

- First definition in this order wins unless a fix file covers the field: base, `01`-`06`, `F<NN>` ascending, `00-merge-fixes-*` last.
- Fix-file rows override whole atoms or single grant rows; the report shows what changed.
- Decide with `data-model/99-reconciliation.md`: rulings R1-R24, S1-S16 and T1-T5 win over a domain file; later rounds and the interview patches (`96`, `98`) win over earlier text; the owner domain of an entity wins over a consumer.
- Dynamic atoms (`workflow.transition.<from>.<to>`, `field.<key>.view|edit`) are families; only the family id is registered.
