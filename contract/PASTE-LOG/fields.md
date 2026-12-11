# Paste log: `fields.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `fields.yaml` | F06 section 4.5 (F06b operations) | 2026-12-10 | the F06-17 squash commit (draqen-docs source `bf2a843`) | not run (F28-U39) | not run (F28-U37) |

## fields.yaml (F06-17, 2026-12-10)

Source: `features/F06-workflow-fields-gates.md` section 4.5, second YAML block, 28 operations (all pasted). Adaptations:

| Change | Why |
|---|---|
| `x-cost: N` became `{ base: N }`; `1/obj` became `{ base: 1, per_item: 1, item_param: first }` | Canonical `x-cost` object. |
| `x-entitlement: null` added to the operations without the key | F00-U74. |
| Several atoms: first atom in `x-permissions`, the rest in a comment (`createField`, `getFieldConfigMatrix`, `restoreFieldConfigVersion`, `getRoleFieldAccess`) | Same open owner convention as `issues.yaml`. |
| `x-permissions-by-input: {is_role_field: [role_field.manage]}` of `createField` moved to the comment | Unknown `x-*` is rejected; the atom depends on the body, so the handler checks it. OPEN: `x-permissions-conditional`. |
| `common.yaml#/components/parameters/IfNoneMatch` (does not exist) became an inline `If-None-Match` header parameter on the two `field-config` reads | Same as `issues.yaml` and `developer-platform.yaml`; no shared parameter exists. |
| `./common.yaml#` became `common.yaml#` | Convention. |
| Parameter `Id` became `FieldId`; schema `I18n` became `FieldI18n` | RULE-3 component clash with `webhooks-apikeys-oauth.yaml` and `workflow.yaml`. |
| Root `x-draqen-stability: designed` | No handler yet. |

Checked: canonical extension names only, atoms and entitlements exist in the catalogue, no secret field, no URL format field (the `url` field type is an enum value, not a schema field).

Not done: conformance tests against real handlers and the SDK build (no handlers yet); see `workflow.md`. Tests: `contract/workflow_fields_ops_test.go` and `tools/contract/merge/workflow_fields_test.go`.

## x-permissions-mode sweep (2026-12-11)

Source: F06 section 4.5 table (header "Atoms (all)"), `x-permissions-mode` convention of lane A (`PASTE-LOG/README.md`).

- Mode `all`: `getFieldConfigMatrix` (`field.config.read`, `field.definition.read`), `restoreFieldConfigVersion` (`config.version.restore`, `field.config.publish`), `getRoleFieldAccess` (`field.config.read`, `role.read`). Removed from the first-atom registry.
- Mode `any`: `getFieldChangeJob`, `rollbackFieldChangeJob`, `cancelFieldChangeJob` now list `[field.convert, field.backfill]` (doc: "`field.convert` or `field.backfill`"; the paste kept only `field.convert`). Both atoms exist in the catalogue.
- OPEN, left as first atom plus comment: `createField` (`role_field.manage` only when `is_role_field` is set). It stays in `catalogue_firstatom_f06_test.go`.
- OPEN, doc silent: the list/restore pair `GET`/`POST /field-configs/versions...` is documented per operation, so each keeps its single atom.

Owner decision A3 (2026-12-11): CLOSED, replaces the OPEN note on `createField`. It lists `[field.definition.manage, role_field.manage]` with `x-permissions-mode: all` (F06 section 4.1: `role_field.manage` if the field is a role field; no ANY-of statement). The handler still narrows by `is_role_field` (known over-restriction until the authorisation wiring reads the mode). Removed from the first-atom registry; `catalogue_firstatom_f06_test.go` is deleted. `contract/permmode_sweep_c_test.go` pins it.
