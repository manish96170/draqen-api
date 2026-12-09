# lint-lines

Small-files rule (ADR-011 section 3, ci-cd.md "Small-file rule", F00 8.14). Implements the spec named `tools/lint/smallfiles` in the docs.

- Counts non-blank, non-comment-only lines. `handler_*.go` <= 80, other `.go` (incl. tests) <= 150.
- Fails on functions > 100 lines (warns > 60); `util*.go`/`helpers*.go` with > 3 funcs.
- Excluded: `internal/gen/**`, `*.pb.go`, `*.sql.go`, sqlc output, `testdata/**`.
- Allow-list `allow.txt`: `path | reason: ... | owner: ...`. Needs CODEOWNERS approval; the list must shrink. Lanes add rows to `allow.d/<lane>.txt`, which is read as well.

Run: `make lint-lines`. Output `file:line: rule: message`; exit 1 on failure.
