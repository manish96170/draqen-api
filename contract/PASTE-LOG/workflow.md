# Paste log: `workflow.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `workflow.yaml` | F06 section 4.5 | 2026-12-10 | the F06-17 squash commit (draqen-docs source `bf2a843`) | not run (F28-U39) | not run (F28-U37) |

## workflow.yaml (F06-17, 2026-12-10)

Source: `features/F06-workflow-fields-gates.md` section 4.5, first YAML block (27 operations). The paste has 23 operations. Adaptations:

| Change | Why |
|---|---|
| `GET/POST /issue-types`, `PATCH /issue-types/{id}` and `POST /issue-types/{id}/archive` (`listIssueTypes`, `createIssueType`, `updateIssueType`, `archiveIssueType`) are not pasted; `restoreIssueType` stays at `POST /issue-types/{type_id}/restore` and returns `issues.yaml` `IssueType`; local `IssueType`, `IssueTypeInput`, `IssueTypePatch`, `IssueTypePage` removed | `issues.yaml` (F04-U01, merged first) already owns these paths, methods and operation ids; the merge rejects both. OPEN (owner): F06a lists issue types as its own, F04 4.12 pasted the CRUD. The two shapes differ (F04 archives with `DELETE`, F06 with `POST .../archive`; `expected_version`, `allowed_parent_ids` against `allowed_parent_type_ids`). Nothing decided here. |
| `x-cost: N` became `x-cost: { base: N }`; `1/obj` became `{ base: 1, per_item: 1, item_param: first }` | Canonical `x-cost` object (same as `issues.yaml`). |
| `x-entitlement: null` added to the 15 operations without the key | F00-U74. |
| `x-permissions` with several atoms keeps the first atom; the rest is a comment on the line (`restoreWorkflowVersion`: `workflow.publish`) | Same open convention as `issues.yaml` and `identity.yaml`; owner convention undecided. |
| `x-permissions-by-op` of `patchWorkflowDraft` (`transition.*` and `acl.*` need `workflow.transitions.edit`, `gate.*` `gate.manage`, `status.set_sla_pause` `sla.policy.manage`) moved to the comment on `x-permissions` | The routes generator rejects an unknown `x-*`. The atoms depend on the body, so the handler checks them. OPEN: an `x-permissions-conditional` extension, owner decision. |
| `./common.yaml#` became `common.yaml#`; `responses/Unauthenticated` became `responses/Unauthorized` | The shared response is named `Unauthorized`. |
| Local response `GateFailed` removed; `GateFailedProblem` (with `gate`, `gates[]`, `transition`) stays as an unreferenced schema | `common.yaml` owns `GateFailed`. OPEN: the section 4.3 payload is owner decision M04, same as `issues.yaml`. |
| Renamed to avoid a component clash with other fragments: parameter `Id` to `WorkflowId`; schemas `Draft` to `WorkflowDraft`, `DraftResult` to `WorkflowDraftResult`, `GateFailure` to `WorkflowGateFailure`, `I18n` to `WorkflowI18n`, `JobRef` to `WorkflowJobRef`, `PublishResult` to `WorkflowPublishResult` | RULE-3: a module component that clashes is prefixed with the module name (`issues.yaml`, `identity.yaml` and `webhooks-apikeys-oauth.yaml` define the plain names). |
| The version-restore `comment` got `maxLength: 500` | Hygiene of PR #136 (bounded free text). |
| Root `x-draqen-stability: designed`, header comments, `servers` kept | No handler exists yet (F06-06 builds them, and depends on this unit). The generator checks names and types but emits no route. Remove the marker in the unit that builds the handlers. |

Checked: canonical extension names only, every permission atom and entitlement key exists in the catalogue snapshot, no secret field, no URL field, no `security` override.

Not done here: the row also names `internal/workflow/contract_test.go`, "every operation has a conformance test hitting a real handler" and "generated SDK builds". No handler exists (F06-06 and later), no stub or SDK generator is wired for fragments yet. Tests follow the earlier pastes: `contract/workflow_fields_ops_test.go` and `tools/contract/merge/workflow_fields_test.go`; `tools/gen/routes/catalogue_firstatom_f06_test.go` records the commented-atom operations. `redocly lint` was not run locally.

## x-permissions-mode sweep (2026-12-11)

Source: F06 section 4.5 table (header "Atoms (all)"), `x-permissions-mode` convention of lane A (`PASTE-LOG/README.md`).

- `restoreWorkflowVersion`: `[config.version.restore, workflow.publish]`, mode `all` (doc: `config.version.restore` + `workflow.publish`). Removed from the first-atom registry.
- OPEN, left as first atom plus comment (the extra atoms depend on the body): `patchWorkflowDraft` (`transition.*` and `acl.*` also `workflow.transitions.edit`, `gate.*` also `gate.manage`, `status.set_sla_pause` also `sla.policy.manage`). It stays in `catalogue_firstatom_f06_test.go`.
- OPEN, doc names a conditional second atom the fragment does not carry: `putTeamIssueTypes` (`issue_type.enable`, plus `team.settings.workflow.edit` when the default workflow changes).

Owner decision A3 (2026-12-11, the stricter reading of atoms): CLOSED, replaces the OPEN notes of the sweep above. `patchWorkflowDraft` lists `[workflow.edit, workflow.transitions.edit, gate.manage, sla.policy.manage]` and `putTeamIssueTypes` lists `[issue_type.enable, team.settings.workflow.edit]`, both `x-permissions-mode: all`. The doc (section 4.1 table) says "also" for the body-dependent atoms (`transition.*`/`acl.*`, `gate.*`, `status.set_sla_pause`) and "for default workflow" for the team atom; it has no ANY-of statement, so conditional atoms are `all`. Known over-restriction, to revisit when the authorisation wiring reads the mode: the handler still narrows by body op. `patchWorkflowDraft` left the first-atom registry; `catalogue_firstatom_f06_test.go` is deleted (its list is empty). `contract/permmode_sweep_c_test.go` pins atoms and mode.

## workflow-lifecycle.yaml split (F06-06, 2026-12-17)

Five operations of `workflow.yaml` move to `workflow-lifecycle.yaml`, which has no `x-draqen-stability: designed` marker (the routes generator reads the marker per file): `getWorkflow`, `archiveWorkflow`, `restoreWorkflow`, `proposeStatusMapping`, `listGateTypes`. `workflow.yaml` keeps 16 operations and all components; the new file references them as `workflow.yaml#/components/schemas/...` (the merge rewrites the references). Same pattern as `workflow-visibility.yaml` (F06-08).

| Change | Why |
|---|---|
| The five operations are copied unchanged except: `x-auth: bearer` and `x-module: workflow` added; the path parameter `id` is declared on each operation (the `WorkflowId` parameter stays in `workflow.yaml`); examples added for the path and query parameters; `403` and `404` responses added where the operation can answer them | The conformance harness derives requests from examples; the router answers 403 and 404. |
| `archiveWorkflow` and `restoreWorkflow` carry `x-idempotent: claim-only`; `409` of `archiveWorkflow` is `workflow_in_use` (RULE-30, `extensions.code` `workflow.in_use`) | No `IdemStoreBody` wiring for workflow routes in boot, so a replay cannot serve the stored body; claim-only withholds it (same as `putViewMeDisplay`). Both calls are repeatable by design (an archived workflow stays archived). OPEN: switch to `true` when boot wires `IdemStoreBody` with an `Authorize` callback. |

Operations that stay in the designed fragment, and why, are listed in the F06-06 pull request and in the comment of `LifecycleModule` (`internal/workflow/http/module_lifecycle.go`): `listWorkflows`, `listWorkflowVersions` (no stable server cursor key), `createWorkflow` (no service, `workflows.max` limit not wired), `patchWorkflowDraft`, `validateWorkflowDraft`, `publishWorkflowDraft`, `discardWorkflowDraft`, `restoreWorkflowVersion` (handlers built and tested, but boot passes no `workflow` config domain, no settings registry and no SLA applier).
