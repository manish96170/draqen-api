# Contributing to draqen-api

This is a proprietary-licensed project (see [LICENSE](LICENSE)). Source code is visible for review, but code contributions are accepted by invitation only. Pull requests from people who were not invited will be closed. Review suggestions are welcome: please open an issue. Report security problems privately, see [SECURITY.md](SECURITY.md).

The rest of this file describes the workflow for invited contributors.

Binding docs live in the `docs` repo: `ci-cd.md`, `features/F00-platform-kit.md`, `testing-strategy.md`, `adr/002, 011`, `features/_CONVENTIONS-v2.md`. Layout: `docs/repo-layout.md` in the docs repo.

## Work-unit workflow
1. Pick one unit ID from a feature doc (section 10), e.g. `F02-U07`. One unit = one branch = one PR.
2. Branch `<type>/<unit-id>-<slug>` (`feat/F02-U07-issue-update-handler`), `[a-z0-9-/]`, <= 60 chars. Trunk-based: short-lived, < 400 changed lines excluding generated.
3. Test first: write failing `TestRULE_<n>_...` tests for the unit's rules, then implement.
4. Contract first: change `contract/<module>.yaml` before code; run `make gen`; commit generated output.
5. Run `make lint test` (and `dq test <module>`) before pushing. Never push to `main`; merge via the merge queue after CODEOWNERS review.
6. Commits: Conventional Commits `type(scope): summary` (<= 72 chars), footer `Unit: F02-U07`. Migration commits are `feat(db-<module>)` and contain only the migration and its tests.

## Small files (enforced by `make lint-lines`)
- `handler_<op>.go` <= 80 lines, one exported handler per file. Every other file, including tests, <= 150. Functions <= 100 (warn at 60).
- File names in `internal/<module>/`: `handler_`, `service_`, `repo_`, `<op>_test`, plus `module`, `ports`, `types`, `errors`, `doc`.
- No `util.go` / `helpers.go` dumping grounds (> 3 funcs fails).
- Generated code lives in `internal/gen/` and is never edited. The allow-list `tools/lint-lines/allow.txt` needs a reason, an owner and CODEOWNERS approval, and may not grow.

## Reuse rules
- Use `internal/platform/*` (clock, ids, apperr, db, authz, visibility, events, ...) and `internal/testkit`. Never `time.Now()` (use `clock`), raw string SQL, or `http.DefaultClient`.
- Modules talk through each other's `ports.go` interface and events only; no importing another module's repo or internals.
- Do not invent a second fixture loader, error type, pager or id generator. Missing? Request it from the owning feature (F00) in the PR.
- Touch only your module's folder, `db/migrations/<module>/`, and `contract/<module>.yaml`.

## Decisions
ADR index: `docs/ADR.md` (points to the docs repo `adr/`).
