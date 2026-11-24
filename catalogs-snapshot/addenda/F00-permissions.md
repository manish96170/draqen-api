# Addendum F00: permission atoms added by `features/F00-platform-kit.md`

None. F00 introduces no new atom: it enforces the atoms declared in other docs through `authz.Can`, uses `instance.health.read` for `GET /v1/instance/health` (owned by F25) and treats `GET /v1/health` and `GET /v1/version` as public (no atom, no workspace).
