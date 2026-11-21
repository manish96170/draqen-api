# db

- `migrations/<module>/yyyymmddHHMMSS_<name>.sql` (expand) and `.contract.sql` (contract phase). Expand/contract rules: docs/ci-cd.md section 7.
- `queries/<module>/*.sql` sqlc input. Generated Go goes to `internal/gen/sqlc` (excluded from line lint).
- Order of modules: `migrations/modules.yaml`.
