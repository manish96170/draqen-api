# contract/

Per-module OpenAPI 3.1 fragments. The merged `openapi.yaml` and `openapi.public.yaml` are **generated in CI and never committed** (D-14); the UI and SDKs pin the contract version tag and download the merged file published by CI as a release artefact.

**Status: every fragment in this folder is still a 5-line placeholder** (`paths: {}`, version `0.0.0`). Until a fragment passes the paste check (F28-U39) and the drift check (F28-U37), section 4 of the owning feature doc in `../../docs/features/` is **normative** for that fragment. The date a fragment becomes the only contract is recorded in `PASTE-LOG.md`; after that the embedded YAML is deleted from the feature doc.

Order of work: F00-U56 (shared components in `_base.yaml` and `common.yaml`), F04-U01 (`issues.yaml`), F19-01 (`webhooks-apikeys-oauth.yaml`), F28-U01 (`developer-platform.yaml`), F28-U39 (paste check). This README is created as a stub and extended by F00-U56 and F28-U40 (roles of `_base`, `common`, module files, `operations.json`, `examples/`, `conformance/`, one naming rule `<module>.yaml` kebab-case, one owner per file; the legacy names `f21-data.yaml` and `f22-*.yaml` are listed for rename).

Contract extensions used by the fragments: `x-permission`, `x-entitlement`, `x-rate-cost`, `x-idempotent`, `x-reveal-once`, `x-mints-secret` (an operation that returns a new secret or confers authority; the lint rule of F28-U02 requires the minting checks), `x-escalation-check`, `x-write-envelope: issue-family|bare` (shape of a write response), `x-slice` (`core|ff` for F04, `a|b|c` for F19 and F28). `Problem.code` is an open string.
